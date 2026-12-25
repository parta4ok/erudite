//go:build KVS_TEST_L1

package nats

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"

	"github.com/parta4ok/kvs/toolkit/pkg/testlogs"
)

// l1Delivery — одна доставка: момент вызова обработчика и её номер.
type l1Delivery struct {
	at  time.Time
	num uint64
}

// l1Env — стрим, субъект и потребитель одного теста, уникальные меткой
// времени; ackWait == 0 — умолчание сервера (30 с).
type l1Env struct {
	js      nats.JetStreamContext
	url     string
	subject string
	stream  string
	durable string
}

func newL1Env(t *testing.T, ackWait time.Duration) *l1Env {
	t.Helper()

	url := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, url, "TEST_NATS_CONN is not set")

	admin, err := nats.Connect(url)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Drain() })

	js, err := admin.JetStream()
	require.NoError(t, err)

	marker := time.Now().UnixNano()
	env := &l1Env{
		js:      js,
		url:     url,
		subject: fmt.Sprintf("settle.l1.%d", marker),
		stream:  fmt.Sprintf("settle_l1_stream_%d", marker),
		durable: fmt.Sprintf("settle_l1_durable_%d", marker),
	}

	_, err = js.AddStream(&nats.StreamConfig{
		Name:     env.stream,
		Subjects: []string{env.subject},
		Storage:  nats.MemoryStorage,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = js.DeleteStream(env.stream) })

	cfg := &nats.ConsumerConfig{
		Durable:       env.durable,
		FilterSubject: env.subject,
		AckPolicy:     nats.AckExplicitPolicy,
	}
	if ackWait != 0 {
		cfg.AckWait = ackWait
	}
	_, err = js.AddConsumer(env.stream, cfg)
	require.NoError(t, err)

	return env
}

// startPort запускает порт на окружении теста; остановка порта и отмена
// контекста остаются за вызывающим.
func (e *l1Env) startPort(t *testing.T, h Handler) (*Port, context.CancelFunc, <-chan error) {
	t.Helper()

	p, err := NewPort(Config{
		Conn:    e.url,
		Stream:  e.stream,
		Durable: e.durable,
		Subject: e.subject,
	}, WithHandler(h))
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	startErr := make(chan error, 1)
	go func() { startErr <- p.Start(ctx) }()

	return p, cancel, startErr
}

// deliveredNum — номер доставки из метаданных сообщения.
func deliveredNum(msg *nats.Msg) uint64 {
	md, err := msg.Metadata()
	if err != nil || md == nil {
		return 0
	}
	return md.NumDelivered
}

// awaitStartErr требует возврата Start после отмены контекста.
func awaitStartErr(t *testing.T, startErr <-chan error) {
	t.Helper()

	select {
	case err := <-startErr:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("port did not stop after context cancellation")
	}
}

// RD «Подтверждение после обработки»: «Auth недоступен при первой доставке»,
// «Reporting запущен раньше auth» и RD «Доставка отчёта получателю»:
// «SMTP недоступен» — одна проверка на настоящем сервере. Временная ошибка
// оставляет сообщение неподтверждённым, повторная доставка приходит не раньше
// первой паузы (RD «Повторная доставка с паузой»: «Пауза растёт»), успех
// подтверждается, повтора больше нет.
func TestPort_TemporaryErrorRetriedAfterFirstPause(t *testing.T) {
	env := newL1Env(t, 0)

	var mu sync.Mutex
	var got []l1Delivery

	p, cancel, startErr := env.startPort(t, func(msg *nats.Msg) error {
		mu.Lock()
		got = append(got, l1Delivery{at: time.Now(), num: deliveredNum(msg)})
		n := len(got)
		mu.Unlock()
		if n == 1 {
			return errors.New("auth unavailable") // подмена сервиса: временная ошибка
		}
		return nil
	})
	t.Cleanup(func() { _ = p.Stop(context.Background()) })
	t.Cleanup(cancel)

	_, err := env.js.Publish(env.subject, []byte("session-result"))
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 2
	}, 15*time.Second, 50*time.Millisecond, "message must be redelivered")

	mu.Lock()
	first, second := got[0], got[1]
	mu.Unlock()

	require.Equal(t, uint64(1), first.num)
	require.Equal(t, uint64(2), second.num)
	require.GreaterOrEqual(t, second.at.Sub(first.at), retryDelays[0],
		"redelivery must not come earlier than the first pause")

	require.Eventually(t, func() bool {
		info, err := env.js.ConsumerInfo(env.stream, env.durable)
		return err == nil && info.AckFloor.Stream == 1 && info.NumAckPending == 0
	}, 10*time.Second, 100*time.Millisecond, "successful delivery must be acknowledged")

	mu.Lock()
	require.Len(t, got, 2) // подтверждённое сообщение больше не доставляется
	mu.Unlock()

	cancel()
	awaitStartErr(t, startErr)
}

// Ошибка с ErrTerminal (RD «Окончательные исходы события», исход порта):
// подтверждение с первого раза и Error в журнале, повторной доставки нет.
func TestPort_TerminalErrorAckedWithoutRedelivery(t *testing.T) {
	logs := testlogs.CaptureLogs(t)
	env := newL1Env(t, 0)

	var mu sync.Mutex
	var got []l1Delivery

	p, cancel, startErr := env.startPort(t, func(msg *nats.Msg) error {
		mu.Lock()
		got = append(got, l1Delivery{at: time.Now(), num: deliveredNum(msg)})
		mu.Unlock()
		return errors.Join(ErrTerminal, errors.New("group not found"))
	})
	t.Cleanup(func() { _ = p.Stop(context.Background()) })
	t.Cleanup(cancel)

	_, err := env.js.Publish(env.subject, []byte("session-result"))
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 1
	}, 10*time.Second, 50*time.Millisecond, "message must be delivered")

	require.Eventually(t, func() bool {
		info, err := env.js.ConsumerInfo(env.stream, env.durable)
		return err == nil && info.AckFloor.Stream == 1 && info.NumAckPending == 0
	}, 10*time.Second, 100*time.Millisecond, "terminal error must be acknowledged on first delivery")

	mu.Lock()
	require.Len(t, got, 1)
	mu.Unlock()

	require.True(t, testlogs.LogContains(logs.String(), "level=ERROR", env.subject,
		"group not found", "attempt=1"),
		"expected Error record with subject, reason and attempt")

	cancel()
	awaitStartErr(t, startErr)
}

// Факт 1 design.md: пауза NakWithDelay длиннее AckWait держится сервером
// (AckWait 1 с, пауза 3 с). Уточнение к Risks (сервер 2.11.7, source
// server/consumer.go processNak): Nak с задержкой НЕ освобождает слот
// немедленно — сообщение остаётся в ожидании всю паузу; слот освобождается
// по истечении паузы вместе с готовностью повторной доставки.
func TestPort_NakDelayLongerThanAckWaitHeldByServer(t *testing.T) {
	// Пауза порта подменяется на 3 с — чтобы пауза длиннее AckWait проверялась
	// за секунды; сама политика пауз — таблица unit-теста.
	prevDelays := retryDelays
	retryDelays = []time.Duration{3 * time.Second}
	t.Cleanup(func() { retryDelays = prevDelays })

	env := newL1Env(t, time.Second)

	var mu sync.Mutex
	var got []l1Delivery

	p, cancel, startErr := env.startPort(t, func(msg *nats.Msg) error {
		mu.Lock()
		got = append(got, l1Delivery{at: time.Now(), num: deliveredNum(msg)})
		n := len(got)
		mu.Unlock()
		if n == 1 {
			return errors.New("smtp unavailable")
		}
		return nil
	})
	t.Cleanup(func() { _ = p.Stop(context.Background()) })
	t.Cleanup(cancel)

	_, err := env.js.Publish(env.subject, []byte("report"))
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 1
	}, 10*time.Second, 50*time.Millisecond, "message must be delivered")

	// Слот ожидания по факту сервера: во время паузы сообщение числится
	// в ожидании (NumAckPending 1); окно 2 с заведомо меньше паузы 3 с.
	require.Eventually(t, func() bool {
		info, err := env.js.ConsumerInfo(env.stream, env.durable)
		return err == nil && info.NumAckPending == 1
	}, 2*time.Second, 20*time.Millisecond,
		"message must remain in the ack pending slot during the Nak delay")

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 2
	}, 10*time.Second, 50*time.Millisecond, "message must be redelivered")

	mu.Lock()
	first, second := got[0], got[1]
	mu.Unlock()

	require.Equal(t, uint64(2), second.num)
	require.GreaterOrEqual(t, second.at.Sub(first.at), 3*time.Second,
		"redelivery must not come earlier than the Nak delay, longer than AckWait")

	cancel()
	awaitStartErr(t, startErr)
}

// RD «Подтверждение после обработки»: «Штатная остановка во время обработки»
// и RD «Доставка отчёта получателю»: «Остановка во время отправки»: Stop
// отписывается и ждёт работающий обработчик — сообщение подтверждается до
// закрытия соединения, повторной доставки нет.
func TestPort_StopWaitsForHandlerAndAcks(t *testing.T) {
	env := newL1Env(t, time.Second)

	var mu sync.Mutex
	var got []l1Delivery

	release := make(chan struct{})
	var releaseOnce sync.Once
	freeHandler := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(freeHandler)

	p, cancel, startErr := env.startPort(t, func(msg *nats.Msg) error {
		mu.Lock()
		got = append(got, l1Delivery{at: time.Now(), num: deliveredNum(msg)})
		n := len(got)
		mu.Unlock()
		if n == 1 {
			<-release // отправка в работе
		}
		return nil
	})
	t.Cleanup(cancel)

	_, err := env.js.Publish(env.subject, []byte("report"))
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 1
	}, 10*time.Second, 50*time.Millisecond, "message must be delivered")

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopCancel()
	stopped := make(chan error, 1)
	go func() { stopped <- p.Stop(stopCtx) }()

	// Обработчик в работе — Stop не возвращается.
	select {
	case err := <-stopped:
		t.Fatalf("Stop returned while handler in flight: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	freeHandler()

	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not return after handler finished")
	}

	require.Eventually(t, func() bool {
		info, err := env.js.ConsumerInfo(env.stream, env.durable)
		return err == nil && info.AckFloor.Stream == 1 && info.NumAckPending == 0
	}, 10*time.Second, 100*time.Millisecond, "message must be acknowledged before stop")

	mu.Lock()
	require.Len(t, got, 1) // повтора нет
	mu.Unlock()

	cancel()
	awaitStartErr(t, startErr)
}

// RD «Подтверждение после обработки»: «Обработка прервана» и RD «Доставка
// отчёта получателю»: «Отправка не уложилась в таймаут остановки»: обработчик
// дольше таймаута остановки — Stop выходит по таймауту, сообщение не
// подтверждено и доступно повторной доставкой.
func TestPort_StopTimeoutLeavesMessageUnackedAndRedelivered(t *testing.T) {
	env := newL1Env(t, time.Second)

	var mu sync.Mutex
	var got []l1Delivery

	release := make(chan struct{})
	var releaseOnce sync.Once
	freeHandler := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(freeHandler)

	p, cancel, startErr := env.startPort(t, func(msg *nats.Msg) error {
		mu.Lock()
		got = append(got, l1Delivery{at: time.Now(), num: deliveredNum(msg)})
		n := len(got)
		mu.Unlock()
		if n == 1 {
			<-release // дольше таймаута остановки
		}
		return nil
	})
	t.Cleanup(cancel)

	payload := []byte("report")
	_, err := env.js.Publish(env.subject, payload)
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 1
	}, 10*time.Second, 50*time.Millisecond, "message must be delivered")

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer stopCancel()
	stopped := make(chan error, 1)
	go func() { stopped <- p.Stop(stopCtx) }()

	// Обработчик ещё в работе (не отпущен) — Stop обязан выйти по таймауту.
	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Stop blocked on handler beyond its context timeout")
	}

	info, err := env.js.ConsumerInfo(env.stream, env.durable)
	require.NoError(t, err)
	require.Zero(t, info.AckFloor.Stream, "message must not be acknowledged")

	// Повторная доставка: подписка порта снята, сообщение снова доступно
	// после истечения AckWait и достаётся новой подпиской.
	reSub, err := env.js.PullSubscribe(env.subject, env.durable)
	require.NoError(t, err)
	msgs, err := reSub.Fetch(1, nats.MaxWait(5*time.Second))
	require.NoError(t, err, "message must be redelivered")
	require.Len(t, msgs, 1)
	require.Equal(t, payload, msgs[0].Data)
	md, err := msgs[0].Metadata()
	require.NoError(t, err)
	require.Equal(t, uint64(2), md.NumDelivered)

	freeHandler()

	cancel()
	awaitStartErr(t, startErr)
}

// Остановка после закрытия соединения (Start вышел) не пишет ложный Error
// отписки: Unsubscribe по закрытому соединению возвращает ErrConnectionClosed —
// это не ошибка остановки.
func TestPort_StopAfterConnectionClosedNoUnsubscribeErrorLog(t *testing.T) {
	logs := testlogs.CaptureLogs(t)
	env := newL1Env(t, 0)

	p, cancel, startErr := env.startPort(t, func(*nats.Msg) error { return nil })
	t.Cleanup(func() { _ = p.Stop(context.Background()) })
	t.Cleanup(cancel)

	cancel()
	awaitStartErr(t, startErr) // Start вышел — соединение закрыто

	require.NoError(t, p.Stop(context.Background()))
	require.False(t, testlogs.LogContains(logs.String(), "level=ERROR", "nats unsubscribe failure"),
		"unsubscribe on closed connection must not be logged as error")
}
