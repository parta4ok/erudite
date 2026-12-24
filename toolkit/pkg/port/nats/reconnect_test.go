//go:build KVS_TEST_L1

package nats

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

const (
	// Пауза между попытками задаётся через шов WithConnOptions: 60 дефолтных
	// попыток исчерпываются за ~0,3 с; джиттер отключён, чтобы попытка шла
	// ровно раз в reconnectWait. Простой outageMin даёт пятикратный запас:
	// прежний код успевает исчерпать лимит и закрыть соединение окончательно,
	// исправленный — переподключается после возвращения брокера.
	reconnectWait   = 5 * time.Millisecond
	outageMin       = 1500 * time.Millisecond
	downDeadline    = 5 * time.Second
	recoverDeadline = 10 * time.Second
)

// SH «Зависимость восстановилась» (service-health): простой брокера через
// TCP-прокси превышает дефолтный лимит попыток переподключения; после
// возвращения брокера потребитель должен восстановиться без перезапуска
// процесса: Ready сообщает готовность, сообщение, опубликованное после
// восстановления, доходит до обработчика.
func TestReconnect_PortRecoversAfterOutage(t *testing.T) {
	// В красном состоянии цикл выборки крутит «nats fetch failure» без паузы:
	// за дедлайн накапливаются миллионы лог-строк, гасим логгер; после теста
	// возвращаем прежний, чтобы не влиять на остальные тесты пакета.
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	uniq := time.Now().UnixNano()
	subject := fmt.Sprintf("reconnect.port.%d", uniq)
	stream := fmt.Sprintf("reconnect_port_stream_%d", uniq)
	durable := fmt.Sprintf("reconnect_port_durable_%d", uniq)

	admin, err := nats.Connect(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { admin.Close() })

	adminJS, err := admin.JetStream()
	require.NoError(t, err)

	_, err = adminJS.AddStream(&nats.StreamConfig{
		Name:     stream,
		Subjects: []string{subject},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = adminJS.DeleteStream(stream) })

	_, err = adminJS.AddConsumer(stream, &nats.ConsumerConfig{
		Durable:       durable,
		FilterSubject: subject,
		AckPolicy:     nats.AckExplicitPolicy,
	})
	require.NoError(t, err)

	proxy, err := startTCPProxy(strings.TrimPrefix(upstream, "nats://"))
	require.NoError(t, err)
	t.Cleanup(proxy.stop)

	messages := make(chan string, 8)
	p, err := NewPort(Config{
		Conn:    proxy.url(),
		Stream:  stream,
		Durable: durable,
		Subject: subject,
	},
		WithHandler(func(msg *nats.Msg) error {
			messages <- string(msg.Data)
			return nil
		}),
		WithConnOptions(
			nats.ReconnectWait(reconnectWait),
			nats.ReconnectJitter(0, 0)))
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	startErr := make(chan error, 1)
	go func() { startErr <- p.Start(ctx) }()
	t.Cleanup(func() { _ = p.Stop(context.Background()) })
	t.Cleanup(cancel)

	// Базовая линия: до простоя сообщения дошли до обработчика.
	sanity := "before-outage"
	_, err = adminJS.Publish(subject, []byte(sanity))
	require.NoError(t, err)
	waitMessage(t, messages, startErr, sanity, recoverDeadline)

	outageStart := time.Now()
	proxy.fail()

	require.Eventually(t, func() bool { return p.Ready(ctx) != nil },
		downDeadline, 10*time.Millisecond,
		"ready must report nats degradation during broker outage")

	// Простой держится не меньше outageMin с момента отказа — фиксированная
	// пауза только на сам простой.
	if remain := outageMin - time.Since(outageStart); remain > 0 {
		time.Sleep(remain)
	}
	require.NoError(t, proxy.recover())

	require.Eventually(t, func() bool { return p.Ready(ctx) == nil },
		recoverDeadline, 10*time.Millisecond,
		"consumer did not recover within %s after broker recovery", recoverDeadline)

	after := "after-outage"
	_, err = adminJS.Publish(subject, []byte(after))
	require.NoError(t, err)
	waitMessage(t, messages, startErr, after, recoverDeadline)
}

func waitMessage(t *testing.T, messages <-chan string, startErr <-chan error, want string, deadline time.Duration) {
	t.Helper()
	timer := time.NewTimer(deadline)
	defer timer.Stop()
	select {
	case got := <-messages:
		require.Equal(t, want, got)
	case err := <-startErr:
		t.Fatalf("port start failed: %v", err)
	case <-timer.C:
		t.Fatalf("message %q did not reach the handler within %s", want, deadline)
	}
}

// tcpProxy имитирует брокера: пересылает байты в upstream. fail — «отказ
// NATS»: слушатель и все живые соединения закрываются, новые подключения
// получают отказ; recover — снова слушает тот же адрес.
type tcpProxy struct {
	upstream string
	addr     string

	mu     sync.Mutex
	ln     net.Listener
	active map[net.Conn]struct{}
}

func startTCPProxy(upstream string) (*tcpProxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &tcpProxy{
		upstream: upstream,
		addr:     ln.Addr().String(),
		ln:       ln,
		active:   make(map[net.Conn]struct{}),
	}
	go p.acceptLoop(ln)
	return p, nil
}

func (p *tcpProxy) url() string { return "nats://" + p.addr }

func (p *tcpProxy) acceptLoop(ln net.Listener) {
	for {
		down, err := ln.Accept()
		if err != nil {
			return
		}
		p.track(down)
		p.forward(down)
	}
}

func (p *tcpProxy) forward(down net.Conn) {
	up, err := net.Dial("tcp", p.upstream)
	if err != nil {
		p.untrack(down)
		_ = down.Close()
		return
	}
	p.track(up)
	go p.pipe(down, up)
	go p.pipe(up, down)
}

func (p *tcpProxy) pipe(from, to net.Conn) {
	_, _ = io.Copy(to, from)
	p.untrack(from, to)
	_ = from.Close()
	_ = to.Close()
}

func (p *tcpProxy) fail() {
	p.mu.Lock()
	ln := p.ln
	p.ln = nil
	conns := make([]net.Conn, 0, len(p.active))
	for c := range p.active {
		conns = append(conns, c)
	}
	p.mu.Unlock()

	if ln != nil {
		_ = ln.Close()
	}
	for _, c := range conns {
		_ = c.Close()
	}
}

func (p *tcpProxy) recover() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ln != nil {
		return nil
	}
	ln, err := net.Listen("tcp", p.addr)
	if err != nil {
		return fmt.Errorf("proxy re-listen %s: %w", p.addr, err)
	}
	p.ln = ln
	go p.acceptLoop(ln)
	return nil
}

func (p *tcpProxy) stop() {
	p.mu.Lock()
	ln := p.ln
	p.ln = nil
	conns := make([]net.Conn, 0, len(p.active))
	for c := range p.active {
		conns = append(conns, c)
	}
	p.mu.Unlock()

	if ln != nil {
		_ = ln.Close()
	}
	for _, c := range conns {
		_ = c.Close()
	}
}

func (p *tcpProxy) track(conns ...net.Conn) {
	p.mu.Lock()
	for _, c := range conns {
		p.active[c] = struct{}{}
	}
	p.mu.Unlock()
}

func (p *tcpProxy) untrack(conns ...net.Conn) {
	p.mu.Lock()
	for _, c := range conns {
		delete(p.active, c)
	}
	p.mu.Unlock()
}
