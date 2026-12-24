package nats

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// fakeDelivery подменяет ответ серверу: считает подтверждения и паузы повтора.
type fakeDelivery struct {
	metadata *nats.MsgMetadata
	metaErr  error
	acks     int
	naks     int
	nakDelay time.Duration
}

func (f *fakeDelivery) Metadata() (*nats.MsgMetadata, error) { return f.metadata, f.metaErr }

func (f *fakeDelivery) Ack(_ ...nats.AckOpt) error {
	f.acks++
	return nil
}

func (f *fakeDelivery) NakWithDelay(delay time.Duration, _ ...nats.AckOpt) error {
	f.naks++
	f.nakDelay = delay
	return nil
}

var _ delivery = (*fakeDelivery)(nil)

// captureLogs: порт пишет через slog по умолчанию — перехватываем записи
// в буфер, после теста возвращаем прежний логгер. Тесты с перехватом не
// запускаются параллельно.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	logs := &bytes.Buffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	return logs
}

// logContains сообщает, есть ли в логе запись, содержащая все подстроки wants.
func logContains(logs string, wants ...string) bool {
	for _, record := range strings.Split(logs, "\n") {
		found := true

		for _, want := range wants {
			if !strings.Contains(record, want) {
				found = false
				break
			}
		}

		if found {
			return true
		}
	}

	return false
}

func newTestPort(t *testing.T) *Port {
	t.Helper()

	p, err := NewPort(Config{
		Conn:    "nats://settle.test",
		Stream:  "settle_test_stream",
		Durable: "settle_test_durable",
		Subject: "settle.test",
	}, WithHandler(func(_ *nats.Msg) error { return nil }))
	require.NoError(t, err)

	return p
}

// RD «Повторная доставка с паузой»: таблица «попытка → пауза» — попытки 1–3
// дают 5 с, 30 с, 2 мин, четвёртая и далее — 10 минут. Ветки отброса нет:
// любая попытка повторяется («Пауза повторяется», «Зависимость была недоступна
// дольше часа»). Попытка 0 — ошибка чтения метаданных, считается первой.
func TestPort_RetryDelay(t *testing.T) {
	p := newTestPort(t)

	cases := []struct {
		attempt uint64
		want    time.Duration
	}{
		{attempt: 0, want: 5 * time.Second},
		{attempt: 1, want: 5 * time.Second},
		{attempt: 2, want: 30 * time.Second},
		{attempt: 3, want: 2 * time.Minute},
		{attempt: 4, want: 10 * time.Minute},
		{attempt: 5, want: 10 * time.Minute},
		{attempt: 100, want: 10 * time.Minute},
		{attempt: 1_000_000, want: 10 * time.Minute},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("attempt_%d", tc.attempt), func(t *testing.T) {
			require.Equal(t, tc.want, p.retryDelay(tc.attempt))
		})
	}
}

// D2 «nil» — подтверждение без записи в журнал.
func TestPort_Settle_SuccessAcksWithoutLog(t *testing.T) {
	logs := captureLogs(t)
	p := newTestPort(t)
	d := &fakeDelivery{metadata: &nats.MsgMetadata{NumDelivered: 1}}

	p.settle(d, nil)

	require.Equal(t, 1, d.acks)
	require.Equal(t, 0, d.naks)
	require.Empty(t, logs.String())
}

// D2 «ошибка с ErrTerminal» — подтверждение и Error с субъектом, причиной и
// номером попытки. Маркер соединён с ошибкой домена errors.Join: errors.Is
// находит и маркер порта, и sentinel домена.
func TestPort_Settle_TerminalErrorAcksAndLogsError(t *testing.T) {
	logs := captureLogs(t)
	p := newTestPort(t)
	d := &fakeDelivery{metadata: &nats.MsgMetadata{NumDelivered: 2}}

	errDomain := errors.New("group not found")
	err := errors.Join(ErrTerminal, errDomain)
	require.ErrorIs(t, err, ErrTerminal)
	require.ErrorIs(t, err, errDomain)

	p.settle(d, err)

	require.Equal(t, 1, d.acks)
	require.Equal(t, 0, d.naks)
	require.True(t, logContains(logs.String(), "level=ERROR", "settle.test",
		"group not found", "attempt=2"), "expected Error record with subject, reason and attempt")
}

// D2 «иная ошибка» — NakWithDelay с паузой по номеру попытки и Warn с номером
// попытки и паузой; подтверждения нет. RD «Повторная доставка с паузой»:
// «Пауза растёт» (попытки 1–3), «Пауза повторяется» (попытки 4, 5, 100 —
// 10 минут, подтверждения нет).
func TestPort_Settle_TemporaryErrorNaksWithPause(t *testing.T) {
	cases := []struct {
		attempt uint64
		want    time.Duration
	}{
		{attempt: 1, want: 5 * time.Second},
		{attempt: 2, want: 30 * time.Second},
		{attempt: 3, want: 2 * time.Minute},
		{attempt: 4, want: 10 * time.Minute},
		{attempt: 5, want: 10 * time.Minute},
		{attempt: 100, want: 10 * time.Minute},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("attempt_%d", tc.attempt), func(t *testing.T) {
			logs := captureLogs(t)
			p := newTestPort(t)
			d := &fakeDelivery{metadata: &nats.MsgMetadata{NumDelivered: tc.attempt}}

			p.settle(d, errors.New("auth unavailable"))

			require.Equal(t, 0, d.acks, "temporary error must not be acknowledged")
			require.Equal(t, 1, d.naks)
			require.Equal(t, tc.want, d.nakDelay)
			require.True(t, logContains(logs.String(), "level=WARN", "settle.test",
				"auth unavailable", fmt.Sprintf("attempt=%d", tc.attempt)),
				"expected Warn record with subject, reason and attempt")
			require.True(t, logContains(logs.String(), "level=WARN", "pause="+tc.want.String()),
				"expected Warn record with pause")
		})
	}
}

// D2: ошибка чтения метаданных — общий путь временной ошибки, как первая
// попытка: NakWithDelay с первой паузой.
func TestPort_Settle_MetadataFailureTreatedAsFirstAttempt(t *testing.T) {
	logs := captureLogs(t)
	p := newTestPort(t)
	d := &fakeDelivery{metaErr: errors.New("metadata unavailable")}

	p.settle(d, errors.New("auth unavailable"))

	require.Equal(t, 0, d.acks)
	require.Equal(t, 1, d.naks)
	require.Equal(t, retryDelays[0], d.nakDelay)
	require.True(t, logContains(logs.String(), "level=WARN", "settle.test", "auth unavailable"),
		"expected Warn record with reason")
}

// D2: Stop сначала отписывается, затем ждёт выхода обработчика не дольше ctx —
// сообщение, выбранное до отписки, дорабатывает и подтверждается.
func TestPort_StopWaitsForHandler(t *testing.T) {
	p := newTestPort(t)

	<-p.inflight // имитируем работающий обработчик

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	stopped := make(chan error, 1)
	go func() { stopped <- p.Stop(ctx) }()

	select {
	case err := <-stopped:
		t.Fatalf("Stop returned while handler in flight: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	p.inflight <- struct{}{}

	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("Stop did not return after handler finished")
	}
}

// Обработчик не работает — Stop возвращается сразу, не дожидаясь таймаута.
func TestPort_StopReturnsWhenIdle(t *testing.T) {
	p := newTestPort(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- p.Stop(ctx) }()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("Stop blocked on idle port")
	}
}
