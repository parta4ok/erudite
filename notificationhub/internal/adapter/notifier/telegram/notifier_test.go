package telegram

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/parta4ok/kvs/notificationhub/internal/cases"
	"github.com/parta4ok/kvs/notificationhub/internal/entities"
	"github.com/stretchr/testify/require"
)

// nextRecorder — следующий канал цепочки: фиксирует вызов и возвращает свою
// ошибку, чтобы показать, что собственная отправка telegram не удалась.
type nextRecorder struct {
	err    error
	called bool
}

func (n *nextRecorder) Notify(_ context.Context, _ entities.Event) error {
	n.called = true
	return n.err
}

func (n *nextRecorder) Next() cases.Notifier { return nil }

func (n *nextRecorder) SetNextNotifier(_ cases.Notifier) {}

// telegramStubAPI — фиктивный Telegram: getMe отвечает сразу, поведение
// sendDocument задаётся тестом. sendHits считает вызовы отправки документа.
func telegramStubAPI(t *testing.T, sendDocument http.HandlerFunc) (*httptest.Server, *int32) {
	t.Helper()

	var sendHits int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "getMe"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"stub"}}`))
		case strings.HasSuffix(r.URL.Path, "sendDocument"):
			atomic.AddInt32(&sendHits, 1)
			sendDocument(w, r)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ts.Close)

	return ts, &sendHits
}

func documentEvent(t *testing.T) entities.Event {
	t.Helper()

	recipient, err := entities.NewUser("student-1", map[string]string{"tg": "123456789"})
	require.NoError(t, err)

	event, err := entities.NewNormalEvent(
		entities.ReportFinishedSession.String(), "html", []byte("<html>report</html>"), recipient)
	require.NoError(t, err)

	return event
}

// study_platform-50a.15: клиент Telegram создавался с http.Client{} без
// таймаута — при недоступном канале вызов висел всё время сетевого таймаута
// ОС, а потребитель подтверждает по одному с AckWait 30 с. Ожидание: вызов
// канала завершается ошибкой не позже таймаута канала с запасом.
func TestNotify_SlowTelegramBoundedByChannelTimeout(t *testing.T) {
	// Тело дочитывается до сна: пока оно не прочитано, сервер не следит
	// за отключением клиента, и httptest.Server.Close в конце теста ждал
	// бы весь сон. После чтения r.Context() отменяется по отключению
	// клиента, и обработчик завершается вместе с таймаутом канала.
	sendDocument := func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		select {
		case <-time.After(5 * sendTimeout):
		case <-r.Context().Done():
		}
	}
	ts, sendHits := telegramStubAPI(t, sendDocument)

	bot, err := newBot("test-token", ts.URL+"/bot%s/%s")
	require.NoError(t, err)

	next := &nextRecorder{err: errors.New("next channel reached")}
	notify := &TelegramNotifier{bot: bot, next: next}

	start := time.Now()
	notifyErr := notify.Notify(context.Background(), documentEvent(t))
	elapsed := time.Since(start)

	require.Error(t, notifyErr, "вызов канала завершается ошибкой, не успехом")
	require.True(t, next.called, "ошибка отправки уходит в следующий канал")
	require.Equal(t, int32(1), atomic.LoadInt32(sendHits))
	require.Less(t, elapsed, sendTimeout+2*time.Second,
		"вызов канала завершается не позже таймаута с запасом")
}

// Отменённый ctx — тоже ошибка: канал не вызывается, сообщение не ждёт
// сетевого таймаута ОС.
func TestNotify_CancelledCtxSkipsSend(t *testing.T) {
	sendDocument := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}
	ts, sendHits := telegramStubAPI(t, sendDocument)

	bot, err := newBot("test-token", ts.URL+"/bot%s/%s")
	require.NoError(t, err)

	next := &nextRecorder{err: errors.New("next channel reached")}
	notify := &TelegramNotifier{bot: bot, next: next}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	notifyErr := notify.Notify(ctx, documentEvent(t))
	elapsed := time.Since(start)

	require.Error(t, notifyErr, "отменённый ctx — ошибка, а не отправка")
	require.True(t, next.called)
	require.Zero(t, atomic.LoadInt32(sendHits), "вызов канала не выполняется по отменённому ctx")
	require.Less(t, elapsed, time.Second, "отменённый ctx не ждёт сети")
}

// При доступном канале поведение прежнее: документ уходит, следующий канал
// не вызывается, Notify без ошибки.
func TestNotify_AvailableTelegramSendSucceeds(t *testing.T) {
	bodies := make(chan []byte, 1)
	sendDocument := func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies <- body
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}
	ts, _ := telegramStubAPI(t, sendDocument)

	bot, err := newBot("test-token", ts.URL+"/bot%s/%s")
	require.NoError(t, err)

	next := &nextRecorder{}
	notify := &TelegramNotifier{bot: bot, next: next}

	notifyErr := notify.Notify(context.Background(), documentEvent(t))
	require.NoError(t, notifyErr)
	require.False(t, next.called, "следующий канал не вызывается при успехе")

	select {
	case body := <-bodies:
		require.Contains(t, string(body), "session_result.html",
			"отправляется документ с именем события")
	case <-time.After(2 * time.Second):
		t.Fatal("запрос sendDocument не дошёл до фиктивного сервера")
	}
}
