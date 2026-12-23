//go:build KVS_TEST_L1

package publisher

import (
	"context"
	"fmt"
	"io"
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
	// Пауза между попытками задаётся через шов NewPublisher: 60 дефолтных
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
// возвращения брокера соединение публикатора должно восстановиться без
// перезапуска процесса: до восстановления Ready сообщает о деградации,
// после — готов и публикация проходит.
func TestReconnect_PublisherRecoversAfterOutage(t *testing.T) {
	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	uniq := time.Now().UnixNano()
	subject := fmt.Sprintf("reconnect.publisher.%d", uniq)
	stream := fmt.Sprintf("reconnect_publisher_stream_%d", uniq)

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

	proxy, err := startTCPProxy(strings.TrimPrefix(upstream, "nats://"))
	require.NoError(t, err)
	t.Cleanup(proxy.stop)

	pub, err := NewPublisher(proxy.url(),
		nats.ReconnectWait(reconnectWait),
		nats.ReconnectJitter(0, 0))
	require.NoError(t, err)
	t.Cleanup(func() { pub.nc.Close() })

	ctx := context.Background()
	require.NoError(t, pub.Ready(ctx))

	outageStart := time.Now()
	proxy.fail()

	require.Eventually(t, func() bool { return pub.Ready(ctx) != nil },
		downDeadline, 10*time.Millisecond,
		"ready must report nats degradation during broker outage")

	// Простой держится не меньше outageMin с момента отказа — фиксированная
	// пауза только на сам простой.
	if remain := outageMin - time.Since(outageStart); remain > 0 {
		time.Sleep(remain)
	}
	require.NoError(t, proxy.recover())

	require.Eventually(t, func() bool { return pub.Ready(ctx) == nil },
		recoverDeadline, 10*time.Millisecond,
		"publisher did not recover within %s after broker recovery", recoverDeadline)

	require.NoError(t, pub.Publish(ctx, subject, []byte(`{"probe":"after-outage"}`)))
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
