//go:build KVS_TEST_L1

package nats_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	natsDriver "github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/reporting/internal/port/nats"
	"github.com/parta4ok/kvs/reporting/internal/port/testdata"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// EC «Единый версионированный контракт» на реальном pull-потребителе: строка
// outbox без версии, чужая version и битое сообщение подтверждаются без
// повторной доставки, сервис не вызан.
func TestConsumer_HandleMessage_SkipsContractViolations(t *testing.T) {
	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	conn, err := natsDriver.Connect(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Drain() })
	js, err := conn.JetStream()
	require.NoError(t, err)

	marker := time.Now().UnixNano()
	streamName := fmt.Sprintf("A5Q_CONSUMER_%d", marker)
	subject := fmt.Sprintf("a5q.consumer.%d.session_result", marker)

	_, err = js.AddStream(&natsDriver.StreamConfig{
		Name:     streamName,
		Subjects: []string{subject},
		Storage:  natsDriver.MemoryStorage,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = js.DeleteStream(streamName) })

	durable := "a5q-consumer-durable"
	_, err = js.AddConsumer(streamName, &natsDriver.ConsumerConfig{
		Durable:       durable,
		FilterSubject: subject,
		AckPolicy:     natsDriver.AckExplicitPolicy,
	})
	require.NoError(t, err)

	sub, err := js.PullSubscribe(subject, durable)
	require.NoError(t, err)

	oldOutboxLine := []byte(`{"event_type":"SessionResultEvent","payload":` +
		`{"user_id":"student-1","questions":{"question":["answer"]}}}`)

	env, err := eventsv1.NewEnvelope(eventsv1.SessionCompletedEventType, eventsv1.SessionCompleted{
		UserID:    "student-1",
		Topics:    []string{"topic1"},
		Questions: []eventsv1.Question{{QuestionID: "2", Subject: "2+2?"}},
		Status:    eventsv1.StatusPassed,
		Score:     75,
	})
	require.NoError(t, err)
	env.Version = "2"
	foreignVersion, err := eventsv1.Marshal(env)
	require.NoError(t, err)

	for _, data := range [][]byte{oldOutboxLine, foreignVersion, []byte("{bad json")} {
		_, err = js.Publish(subject, data)
		require.NoError(t, err)
	}

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	svc := testdata.NewMockService(ctrl)
	consumer, err := nats.NewConsumer(svc)
	require.NoError(t, err)

	msgs, err := sub.Fetch(3, natsDriver.MaxWait(10*time.Second))
	require.NoError(t, err)
	require.Len(t, msgs, 3)

	for _, msg := range msgs {
		consumer.HandleMessage(msg)
	}

	// Подтверждения ушли в сервер: ничего не ждёт повторной доставки.
	require.Eventually(t, func() bool {
		info, err := js.ConsumerInfo(streamName, durable)
		return err == nil && info.NumAckPending == 0
	}, 5*time.Second, 100*time.Millisecond, "messages must be acknowledged")

	_, err = sub.Fetch(1, natsDriver.MaxWait(2*time.Second))
	require.Error(t, err, "no message must be redelivered")
}
