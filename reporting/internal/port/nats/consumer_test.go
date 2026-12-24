package nats_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	natsDriver "github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/parta4ok/kvs/reporting/internal/port/nats"
	"github.com/parta4ok/kvs/reporting/internal/port/testdata"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	natsport "github.com/parta4ok/kvs/toolkit/pkg/port/nats"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const testSubject = "sessions.result"

// testAckReply — ack-субъект JetStream старого формата: метаданные сообщения
// читаются из него (стрим SESSION_STREAM, номер 42, время публикации).
const testAckReply = "$JS.ACK.SESSION_STREAM.session-consumer.1.42.7.1735046400000000000.0"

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

func newConsumer(t *testing.T) (*nats.Consumer, *testdata.MockService) {
	t.Helper()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	svc := testdata.NewMockService(ctrl)
	consumer, err := nats.NewConsumer(svc)
	require.NoError(t, err)

	return consumer, svc
}

func sessionCompletedData(t *testing.T) []byte {
	t.Helper()

	env, err := eventsv1.NewEnvelope(eventsv1.SessionCompletedEventType, eventsv1.SessionCompleted{
		UserID: "student-1",
		Topics: []string{"topic1"},
		Questions: []eventsv1.Question{
			{QuestionID: "2", Subject: "2+2?"},
			{QuestionID: "10", Subject: "3+3?"},
		},
		Answers: []eventsv1.Answer{{QuestionID: "2", Selections: []string{"4"}}},
		Status:  eventsv1.StatusPassed,
		Score:   50,
	})
	require.NoError(t, err)

	data, err := eventsv1.Marshal(env)
	require.NoError(t, err)

	return data
}

// sessionMsg — сообщение JetStream с метаданными из testAckReply: Sub нужен
// драйверу для чтения метаданных, соединения сообщение не требует.
func sessionMsg(t *testing.T) *natsDriver.Msg {
	t.Helper()

	return &natsDriver.Msg{
		Subject: testSubject,
		Data:    sessionCompletedData(t),
		Reply:   testAckReply,
		Sub:     &natsDriver.Subscription{},
	}
}

// EC «Единый версионированный контракт»: «Событие читается по контракту» —
// корректное событие декодируется и уходит в сервис.
func TestConsumer_HandleMessage_DecodesContractEvent(t *testing.T) {
	consumer, svc := newConsumer(t)

	svc.EXPECT().ProcessSessionResult(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, session *entities.SessionResult, _ string) error {
			require.Equal(t, &entities.SessionResult{
				UserID: "student-1",
				Topics: []string{"topic1"},
				Questions: []entities.Question{
					{QuestionID: "2", Subject: "2+2?"},
					{QuestionID: "10", Subject: "3+3?"},
				},
				Answers: []entities.Answer{{QuestionID: "2", Selections: []string{"4"}}},
				Status:  entities.SessionStatusPassed,
				Score:   50,
			}, session)
			return nil
		})

	err := consumer.HandleMessage(sessionMsg(t))
	require.NoError(t, err)
}

// RD «Окончательные исходы события»: «Иная ошибка — временная»: ошибка без
// IsFinal возвращается порту без маркера ErrTerminal — порт повторяет доставку.
// D2: свою запись об ошибке сервиса потребитель не пишет; user_id — в ошибке.
func TestConsumer_HandleMessage_ServiceErrorReturned(t *testing.T) {
	logs := captureLogs(t)
	consumer, svc := newConsumer(t)

	svc.EXPECT().ProcessSessionResult(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(errors.Wrap(entities.ErrInternal, "get linked users with auth client failure"))

	err := consumer.HandleMessage(sessionMsg(t))

	require.ErrorIs(t, err, entities.ErrInternal)
	require.NotErrorIs(t, err, natsport.ErrTerminal)
	require.Contains(t, err.Error(), "user_id student-1")
	require.NotContains(t, logs.String(), "Failed to process event",
		"consumer must not log service errors")
}

// RD «Окончательные исходы события»: перечисленные окончательные ошибки cases
// возвращаются с маркером ErrTerminal — порт подтверждает без повторной
// доставки; в цепочке остаётся и маркер порта, и sentinel домена с причиной.
func TestConsumer_HandleMessage_FinalErrorsMarkedTerminal(t *testing.T) {
	tests := []struct {
		name    string
		svcErr  error
		wantFin error
	}{
		{
			"Событие невалидно по домену",
			errors.Wrap(entities.ErrInvalidParam, "creature new session result failure"),
			entities.ErrInvalidParam,
		},
		{
			"Неверный аргумент в auth",
			errors.Wrap(entities.ErrInvalidParam, "get linked users with auth client failure"),
			entities.ErrInvalidParam,
		},
		{
			"Группа не найдена",
			errors.Wrap(entities.ErrNotFound, "get group title by group id"),
			entities.ErrNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			consumer, svc := newConsumer(t)

			svc.EXPECT().ProcessSessionResult(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(tt.svcErr)

			err := consumer.HandleMessage(sessionMsg(t))

			require.ErrorIs(t, err, natsport.ErrTerminal)
			require.ErrorIs(t, err, tt.wantFin)
			require.Contains(t, err.Error(), tt.svcErr.Error())
			require.Contains(t, err.Error(), "user_id student-1")
		})
	}
}

// RD «Один отчёт на сообщение»: ключ строится из метаданных сообщения — стрим,
// порядковый номер и время публикации.
func TestConsumer_HandleMessage_PassesDedupKeyFromMetadata(t *testing.T) {
	consumer, svc := newConsumer(t)

	svc.EXPECT().ProcessSessionResult(gomock.Any(), gomock.Any(),
		"SESSION_STREAM#42@1735046400000000000").Return(nil)

	err := consumer.HandleMessage(sessionMsg(t))

	require.NoError(t, err)
}

// Ошибка чтения метаданных — временная (ErrInternal, без ErrTerminal);
// причина сохраняется в цепочке (errors.Is) — требование «Ошибка адаптера
// хранит sentinel-ошибку и причину». На практике недостижима: порт читает
// метаданные раньше обработчика.
func TestConsumer_HandleMessage_MetadataErrorIsTemporary(t *testing.T) {
	consumer, _ := newConsumer(t)

	msg := sessionMsg(t)
	msg.Reply = ""
	err := consumer.HandleMessage(msg)

	require.ErrorIs(t, err, entities.ErrInternal)
	require.ErrorIs(t, err, natsDriver.ErrMsgNoReply)
	require.NotErrorIs(t, err, natsport.ErrTerminal)
	require.Contains(t, err.Error(), "user_id student-1")
}

// EC «Строка outbox без версии»: событие, записанное до контракта, —
// подтверждение с предупреждением, сервис не вызан, тело в журнал не попадает.
func TestConsumer_HandleMessage_EventWithoutVersion(t *testing.T) {
	logs := captureLogs(t)
	consumer, _ := newConsumer(t)

	oldOutboxLine := []byte(`{"event_type":"SessionResultEvent","payload":` +
		`{"user_id":"student-1","questions":{"секретный вопрос":["ответ"]}}}`)

	consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: oldOutboxLine})

	require.True(t, logContains(logs.String(), "level=WARN", testSubject,
		"unsupported event version"), "expected Warn record with subject and reason")
	require.False(t, logContains(logs.String(), "level=ERROR", "unsupported event version"),
		"contract violation must not be logged as error")
	require.NotContains(t, logs.String(), "секретный вопрос",
		"message body must not appear in logs")
}

// EC «Событие читается по контракту»: чужая version — предупреждение,
// сервис не вызан, тело в журнал не попадает.
func TestConsumer_HandleMessage_UnsupportedVersion(t *testing.T) {
	logs := captureLogs(t)
	consumer, _ := newConsumer(t)

	env, err := eventsv1.NewEnvelope(eventsv1.SessionCompletedEventType, eventsv1.SessionCompleted{
		UserID:    "student-1",
		Topics:    []string{"topic1"},
		Questions: []eventsv1.Question{{QuestionID: "2", Subject: "секретный вопрос"}},
		Status:    eventsv1.StatusPassed,
		Score:     75,
	})
	require.NoError(t, err)
	env.Version = "2"

	data, err := eventsv1.Marshal(env)
	require.NoError(t, err)

	consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: data})

	require.True(t, logContains(logs.String(), "level=WARN", testSubject,
		"unsupported event version"), "expected Warn record with subject and reason")
	require.False(t, logContains(logs.String(), "level=ERROR", "unsupported event version"),
		"contract violation must not be logged as error")
	require.NotContains(t, logs.String(), "секретный вопрос",
		"message body must not appear in logs")
}

// EC «Битое событие»: не-JSON — ошибка контракта, сервис не вызан,
// фрагменты тела в журнал не попадают.
func TestConsumer_HandleMessage_MalformedEvent(t *testing.T) {
	logs := captureLogs(t)
	consumer, _ := newConsumer(t)

	broken := []byte(`{"event_type":"SessionCompleted","version":"1","payload":{"user_id":"студент-секрет`)

	consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: broken})

	require.True(t, logContains(logs.String(), "level=ERROR", testSubject,
		"malformed event message"), "expected Error record with subject and reason")
	require.NotContains(t, logs.String(), "студент-секрет",
		"message body must not appear in logs")
}

// EC «Битое событие»: event_type, не соответствующий ожидаемому — ошибка
// контракта, сервис не вызан, тело в журнал не попадает.
func TestConsumer_HandleMessage_EventTypeMismatch(t *testing.T) {
	logs := captureLogs(t)
	consumer, _ := newConsumer(t)

	env, err := eventsv1.NewEnvelope(eventsv1.ReportReadyEventType, eventsv1.ReportReady{
		Kind:      eventsv1.KindSessionResult,
		Format:    eventsv1.FormatHTML,
		Content:   "контент-секрет",
		Recipient: eventsv1.Recipient{ID: "mentor-1", Contacts: map[string]string{"email": "m@kvs.ru"}},
	})
	require.NoError(t, err)

	data, err := eventsv1.Marshal(env)
	require.NoError(t, err)

	consumer.HandleMessage(&natsDriver.Msg{Subject: testSubject, Data: data})

	require.True(t, logContains(logs.String(), "level=ERROR", testSubject,
		"event type mismatch"), "expected Error record with subject and reason")
	require.NotContains(t, logs.String(), "контент-секрет",
		"message body must not appear in logs")
}
