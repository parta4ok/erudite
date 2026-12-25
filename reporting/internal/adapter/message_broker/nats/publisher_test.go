package nats_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	natsDriver "github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/reporting/internal/adapter/message_broker/nats"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/broker/nats/publisher"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	"github.com/stretchr/testify/require"
)

// fakePublisher — шов адаптера: запоминает субъект, тело и опции одного
// опубликованного сообщения.
type fakePublisher struct {
	subject string
	message []byte
	opts    []publisher.PublishOpt
}

func (p *fakePublisher) Publish(_ context.Context, subject string, message []byte,
	opts ...publisher.PublishOpt,
) error {
	p.subject = subject
	p.message = message
	p.opts = opts
	return nil
}

func newReportEvent(t *testing.T, kind entities.MessageType,
) (*nats.Publisher, entities.Event, *fakePublisher) {
	t.Helper()

	recipient := &entities.User{
		ID:       "mentor-1",
		Name:     "mentor@kvs.ru",
		Fullname: "Секретный Ментор",
		Contacts: map[string]string{"email": "mentor@kvs.ru"},
		GroupID:  "group-1",
	}
	event, err := entities.NewBaseEvent(
		kind,
		entities.Format(eventsv1.FormatHTML),
		[]byte("<html>Отчёт Секретного Ментора</html>"),
		recipient,
	)
	require.NoError(t, err)

	pub := &fakePublisher{}
	publisher, err := nats.NewPublisher(pub)
	require.NoError(t, err)

	return publisher, event, pub
}

// EC «Событие готовности отчёта»: «Субъект отчёта по сессии» — отчёт по сессии
// публикуется на субъект report.session_result с kind без префикса report.,
// субъект не содержит персональных данных, тело читается контрактом.
func TestReportEvent_SessionResultSubject(t *testing.T) {
	publisher, event, pub := newReportEvent(t, entities.MessageType(
		entities.ReportType+"."+entities.SessionResultType))

	require.NoError(t, publisher.ReportEvent(context.Background(), event))

	require.Equal(t, eventsv1.ReportSessionResultSubject, pub.subject)
	require.NotContains(t, pub.subject, "Секретный",
		"subject must not contain personal data")

	env, err := eventsv1.Unmarshal(pub.message)
	require.NoError(t, err)
	require.Equal(t, eventsv1.ReportReadyEventType, env.EventType)

	report, err := env.ReportReady()
	require.NoError(t, err)
	require.Equal(t, &eventsv1.ReportReady{
		Kind:    eventsv1.KindSessionResult,
		Format:  eventsv1.FormatHTML,
		Content: "<html>Отчёт Секретного Ментора</html>",
		Recipient: eventsv1.Recipient{
			ID:       "mentor-1",
			Contacts: map[string]string{"email": "mentor@kvs.ru"},
		},
	}, report)
}

// Отчёт по сданным темам идёт через тот же издатель: субъект report.passed_topics.
func TestReportEvent_PassedTopicsSubject(t *testing.T) {
	publisher, event, pub := newReportEvent(t, entities.MessageType(
		entities.ReportType+"."+entities.PassedTopicsType))

	require.NoError(t, publisher.ReportEvent(context.Background(), event))

	require.Equal(t, eventsv1.ReportPassedTopicsSubject, pub.subject)

	env, err := eventsv1.Unmarshal(pub.message)
	require.NoError(t, err)

	report, err := env.ReportReady()
	require.NoError(t, err)
	require.Equal(t, eventsv1.KindPassedTopics, report.Kind)
}

// Журнал издателя — только kind: ни отчёта, ни персональных данных получателя.
func TestReportEvent_LogWithoutContent(t *testing.T) {
	logs := &bytes.Buffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	publisher, event, _ := newReportEvent(t, entities.MessageType(
		entities.ReportType+"."+entities.SessionResultType))

	require.NoError(t, publisher.ReportEvent(context.Background(), event))

	require.Contains(t, logs.String(), entities.SessionResultType,
		"expected the publisher to log the report kind")
	require.NotContains(t, logs.String(), "Отчёт Секретного Ментора",
		"report content must not appear in logs")
	require.NotContains(t, logs.String(), "Секретный Ментор",
		"recipient fullname must not appear in logs")
	require.NotContains(t, logs.String(), "mentor@kvs.ru",
		"recipient contacts must not appear in logs")
}

// RD «Один отчёт на сообщение»: «Подтверждение потеряно после публикации»
// (звено «ключ → издатель», D6): ключ события уходит издателю опцией WithMsgID —
// повторная публикация того же ключа отбрасывается сервером.
func TestReportEvent_DedupKeyToPublisher(t *testing.T) {
	publisher, event, pub := newReportEvent(t, entities.MessageType(
		entities.ReportType+"."+entities.SessionResultType))
	const key = "session_stream#42@1735046400"
	event.(*entities.BaseEvent).SetDedupID(key)

	require.NoError(t, publisher.ReportEvent(context.Background(), event))

	require.Len(t, pub.opts, 1, "dedup key must reach the publisher as a single option")
	msg := &natsDriver.Msg{}
	for _, opt := range pub.opts {
		opt(msg)
	}
	require.Equal(t, key, msg.Header.Get(natsDriver.MsgIdHdr))
}

// Событие без ключа публикуется как раньше: издателю не передаётся ни одной опции.
func TestReportEvent_EmptyDedupKeyNoOpts(t *testing.T) {
	publisher, event, pub := newReportEvent(t, entities.MessageType(
		entities.ReportType+"."+entities.SessionResultType))

	require.NoError(t, publisher.ReportEvent(context.Background(), event))

	require.Empty(t, pub.opts, "empty dedup key must not add publish options")
}

// Событие с kind вне перечисления контракта не публикуется.
func TestReportEvent_UnknownKind(t *testing.T) {
	// Kind() отчёта без SetMessageType — вне перечисления контракта.
	publisher, event, pub := newReportEvent(t, entities.NotificationAboutFinishedSession)

	err := publisher.ReportEvent(context.Background(), event)

	require.ErrorIs(t, err, entities.ErrInvalidParam)
	require.Empty(t, pub.subject, "event must not be published")
}
