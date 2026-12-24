//go:build KVS_TEST_L1

package nats_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	natsDriver "github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/question/internal/adapter/message_broker/nats"
	"github.com/parta4ok/kvs/question/internal/entities/event"
	"github.com/parta4ok/kvs/toolkit/pkg/broker/nats/publisher"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	"github.com/stretchr/testify/require"
)

const (
	subject = "sessions.result"
)

var (
	natsUrl = os.Getenv("TEST_NATS_CONN")
)

// Издатель публикует байты outbox как есть: конверт собирается контрактом events/v1
// и на принимающей стороне читается им же.
func TestPublisher_Publish(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	pub, err := publisher.NewPublisher(natsUrl)
	require.NoError(t, err)
	natsStream, err := nats.NewPublisher(pub, subject)
	require.NoError(t, err)

	msgCh := make(chan []byte, 1)
	nc, err := natsDriver.Connect(natsUrl)
	require.NoError(t, err)
	defer nc.Drain()

	sub, err := nc.Subscribe(subject, func(msg *natsDriver.Msg) {
		msgCh <- msg.Data
	})
	require.NoError(t, err)
	defer sub.Unsubscribe()

	require.NoError(t, nc.Flush())

	sent := eventsv1.SessionCompleted{
		UserID: uuid.NewString(),
		Topics: []string{uuid.NewString(), uuid.NewString()},
		Questions: []eventsv1.Question{
			{QuestionID: "2", Subject: uuid.NewString()},
			{QuestionID: "10", Subject: uuid.NewString()},
		},
		Answers: []eventsv1.Answer{
			{QuestionID: "2", Selections: []string{uuid.NewString()}},
		},
		Status: eventsv1.StatusPassed,
		Score:  75,
	}

	env, err := eventsv1.NewEnvelope(eventsv1.SessionCompletedEventType, sent)
	require.NoError(t, err)

	data, err := eventsv1.Marshal(env)
	require.NoError(t, err)

	sessionEvent, err := event.NewSessionCompleteEvent(data)
	require.NoError(t, err)

	err = natsStream.Publish(ctx, sessionEvent)
	require.NoError(t, err)

	select {
	case recv := <-msgCh:
		recvEnv, err := eventsv1.Unmarshal(recv)
		require.NoError(t, err)
		require.Equal(t, eventsv1.SessionCompletedEventType, recvEnv.EventType)

		recvCompleted, err := recvEnv.SessionCompleted()
		require.NoError(t, err)
		require.Equal(t, sent, *recvCompleted)
	case <-ctx.Done():
		t.Errorf("message not received")
	}
}
