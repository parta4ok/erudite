package nats_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"log/slog"
	"strings"
	"testing"

	natsDriver "github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/notificationhub/internal/entities"
	"github.com/parta4ok/kvs/notificationhub/internal/port/nats"
	"github.com/parta4ok/kvs/notificationhub/internal/port/testdata"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	natsport "github.com/parta4ok/kvs/toolkit/pkg/port/nats"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	testSubject         = "report.session_result"
	registrationSubject = "report.short_password"
)

// captureLogs: consumer пишет через slog по умолчанию — перехватываем записи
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

func newConsumer(t *testing.T) (*nats.Consumer, *testdata.MockMessageService) {
	t.Helper()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	svc := testdata.NewMockMessageService(ctrl)
	consumer, err := nats.NewConsumer(svc)
	require.NoError(t, err)

	return consumer, svc
}

func marshalEvent(t *testing.T, eventType string, payload any) []byte {
	t.Helper()

	env, err := eventsv1.NewEnvelope(eventType, payload)
	require.NoError(t, err)

	data, err := eventsv1.Marshal(env)
	require.NoError(t, err)

	return data
}

// EC «Событие готовности отчёта»: «Уведомление по контакту» — событие доходит
// до сервиса: kind и format из события, Payload — байты content, получатель —
// contacts события.
func TestConsumer_HandleMessage_ReportReady(t *testing.T) {
	consumer, svc := newConsumer(t)

	svc.EXPECT().SendMessage(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, event entities.Event) error {
			require.Equal(t, entities.ReportFinishedSession, event.Kind())
			require.Equal(t, entities.Format("html"), event.Format())
			require.Equal(t, []byte("<html>отчёт с ФИО студента</html>"), event.Payload())
			require.Equal(t, "mentor-1", event.GetRecipient().ID)
			require.Equal(t, entities.Contact("m@kvs.ru"),
				event.GetRecipient().Contacts[entities.Email])
			return nil
		})

	data := marshalEvent(t, eventsv1.ReportReadyEventType, eventsv1.ReportReady{
		Kind:   eventsv1.KindSessionResult,
		Format: eventsv1.FormatHTML,
		Content: "<html>отчёт с ФИО студента</html>",
		Recipient: eventsv1.Recipient{
			ID:       "mentor-1",
			Contacts: map[string]string{"email": "m@kvs.ru"},
		},
	})

	consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: data})
}

// EC «Событие динамической регистрации»: «Текстовое уведомление» — код
// регистрации доходит до сервиса как report.short_password формата text.
func TestConsumer_HandleMessage_DynamicRegistrationStarted(t *testing.T) {
	consumer, svc := newConsumer(t)

	svc.EXPECT().SendMessage(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, event entities.Event) error {
			require.Equal(t, entities.ReportShortPassword, event.Kind())
			require.Equal(t, entities.Format("text"), event.Format())
			require.Equal(t, []byte("0421"), event.Payload())
			require.Equal(t, "student-1", event.GetRecipient().ID)
			return nil
		})

	data := marshalEvent(t, eventsv1.DynamicRegistrationStartedEventType,
		eventsv1.DynamicRegistrationStarted{
			Content: "0421",
			Recipient: eventsv1.Recipient{
				ID:       "student-1",
				Contacts: map[string]string{"tg": "12345"},
			},
		})

	consumer.HandleMessage(&natsDriver.Msg{Subject: registrationSubject, Data: data})
}

// RD «Доставка отчёта получателю»: «SMTP недоступен» — ошибка отправки отчёта
// возвращается порту как есть и без ErrTerminal: она временная, сообщение
// вернётся в очередь с паузой; отказ и повторы пишет порт, своя запись
// потребителя не нужна.
func TestConsumer_HandleMessage_ReportSendError(t *testing.T) {
	logs := captureLogs(t)
	consumer, svc := newConsumer(t)

	svc.EXPECT().SendMessage(gomock.Any(), gomock.Any()).Return(entities.ErrInternal)

	data := marshalEvent(t, eventsv1.ReportReadyEventType, eventsv1.ReportReady{
		Kind:   eventsv1.KindSessionResult,
		Format: eventsv1.FormatHTML,
		Content: "<html>отчёт с ФИО студента</html>",
		Recipient: eventsv1.Recipient{
			ID:       "mentor-1",
			Contacts: map[string]string{"email": "m@kvs.ru"},
		},
	})

	err := consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: data})

	require.ErrorIs(t, err, entities.ErrInternal)
	require.NotErrorIs(t, err, natsport.ErrTerminal,
		"send error is temporary: notificationhub has no terminal outcomes")
	require.NotContains(t, logs.String(), "Failed to process event",
		"consumer must not log service errors")
}

// RD «Доставка отчёта получателю»: «Код регистрации не отправлен» — ошибка
// отправки кода возвращается порту как есть и без ErrTerminal: сообщение
// не подтверждено и повторяется по правилу пауз.
func TestConsumer_HandleMessage_RegistrationCodeSendError(t *testing.T) {
	consumer, svc := newConsumer(t)

	svc.EXPECT().SendMessage(gomock.Any(), gomock.Any()).Return(entities.ErrInternal)

	data := marshalEvent(t, eventsv1.DynamicRegistrationStartedEventType,
		eventsv1.DynamicRegistrationStarted{
			Content: "0421",
			Recipient: eventsv1.Recipient{
				ID:       "student-1",
				Contacts: map[string]string{"tg": "12345"},
			},
		})

	err := consumer.HandleMessage(&natsDriver.Msg{Subject: registrationSubject, Data: data})

	require.ErrorIs(t, err, entities.ErrInternal)
	require.NotErrorIs(t, err, natsport.ErrTerminal,
		"send error is temporary: notificationhub has no terminal outcomes")
}

// EC «Строка outbox без версии»: сообщение старого формата (до контракта) —
// подтверждение с предупреждением, сервис не вызан, тело в журнал не попадает.
func TestConsumer_HandleMessage_EventWithoutVersion(t *testing.T) {
	logs := captureLogs(t)
	consumer, _ := newConsumer(t)

	oldLine := []byte(`{"event_type":"report.session_result_Иванов Иван","message_format":"html",` +
		`"message":"` + base64.StdEncoding.EncodeToString([]byte("секретный отчёт")) +
		`","recipient":{"user_id":"mentor-1","contacts":{"email":"m@kvs.ru"}}}`)

	err := consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: oldLine})
	require.NoError(t, err, "contract violation is acknowledged without redelivery")

	logsText := logs.String()
	require.True(t, logContains(logsText, "level=WARN", testSubject, "unsupported event version"),
		"expected Warn record with subject and reason")
	require.False(t, logContains(logsText, "level=ERROR", "unsupported event version"),
		"contract violation must not be logged as error")
	require.NotContains(t, logsText, "секретный отчёт",
		"message body must not appear in logs")
	require.NotContains(t, logsText,
		base64.StdEncoding.EncodeToString([]byte("секретный отчёт")),
		"message body must not appear in logs (base64 form)")
	require.NotContains(t, logsText, "Иванов Иван",
		"message body must not appear in logs")
}

// EC «Событие читается по контракту»: чужая version — подтверждение
// с предупреждением, сервис не вызан, тело в журнал не попадает.
func TestConsumer_HandleMessage_UnsupportedVersion(t *testing.T) {
	logs := captureLogs(t)
	consumer, _ := newConsumer(t)

	env, err := eventsv1.NewEnvelope(eventsv1.ReportReadyEventType, eventsv1.ReportReady{
		Kind:   eventsv1.KindSessionResult,
		Format: eventsv1.FormatHTML,
		Content: "секретный отчёт",
		Recipient: eventsv1.Recipient{
			ID:       "mentor-1",
			Contacts: map[string]string{"email": "m@kvs.ru"},
		},
	})
	require.NoError(t, err)
	env.Version = "2"

	data, err := eventsv1.Marshal(env)
	require.NoError(t, err)

	err = consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: data})
	require.NoError(t, err, "contract violation is acknowledged without redelivery")

	logsText := logs.String()
	require.True(t, logContains(logsText, "level=WARN", testSubject, "unsupported event version"),
		"expected Warn record with subject and reason")
	require.False(t, logContains(logsText, "level=ERROR", "unsupported event version"),
		"contract violation must not be logged as error")
	require.NotContains(t, logsText, "секретный отчёт",
		"message body must not appear in logs")
}

// EC «Битое событие»: не-JSON — подтверждение с ошибкой, сервис не вызан,
// фрагменты тела в журнал не попадают.
func TestConsumer_HandleMessage_MalformedEvent(t *testing.T) {
	logs := captureLogs(t)
	consumer, _ := newConsumer(t)

	broken := []byte(`{"event_type":"ReportReady","version":"1","payload":{"content":"секрет`)

	err := consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: broken})
	require.NoError(t, err, "contract violation is acknowledged without redelivery")

	logsText := logs.String()
	require.True(t, logContains(logsText, "level=ERROR", testSubject, "malformed event message"),
		"expected Error record with subject and reason")
	require.NotContains(t, logsText, "секрет",
		"message body must not appear in logs")
}

// EC «Битое событие»: event_type, который hub не обрабатывает, — подтверждение
// с ошибкой, сервис не вызан, тело в журнал не попадает.
func TestConsumer_HandleMessage_EventTypeMismatch(t *testing.T) {
	logs := captureLogs(t)
	consumer, _ := newConsumer(t)

	data := marshalEvent(t, eventsv1.SessionCompletedEventType, eventsv1.SessionCompleted{
		UserID:    "student-1",
		Topics:    []string{"topic1"},
		Questions: []eventsv1.Question{{QuestionID: "2", Subject: "секретный вопрос"}},
		Status:    eventsv1.StatusPassed,
		Score:     75,
	})

	err := consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: data})
	require.NoError(t, err, "contract violation is acknowledged without redelivery")

	logsText := logs.String()
	require.True(t, logContains(logsText, "level=ERROR", testSubject, "event type mismatch"),
		"expected Error record with subject and reason")
	require.NotContains(t, logsText, "секретный вопрос",
		"message body must not appear in logs")
}
