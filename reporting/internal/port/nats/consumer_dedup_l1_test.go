//go:build KVS_TEST_L1

package nats_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	natsDriver "github.com/nats-io/nats.go"
	natsbroker "github.com/parta4ok/kvs/reporting/internal/adapter/message_broker/nats"
	"github.com/parta4ok/kvs/reporting/internal/adapter/representer"
	"github.com/parta4ok/kvs/reporting/internal/cases"
	"github.com/parta4ok/kvs/reporting/internal/cases/testdata"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	natsconsumer "github.com/parta4ok/kvs/reporting/internal/port/nats"
	toolkitpublisher "github.com/parta4ok/kvs/toolkit/pkg/broker/nats/publisher"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	natsport "github.com/parta4ok/kvs/toolkit/pkg/port/nats"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// RD «Один отчёт на сообщение»: «Подтверждение потеряно после публикации» —
// связка порт + потребитель + настоящий cases на настоящем NATS. Первая
// доставка публикует отчёт и не подтверждается (подтверждение потеряно:
// обработчик отвечает порту ошибкой уже после публикации), повторная
// публикация идёт с тем же ключом — окно дедупа стрима отчётов отбрасывает
// повтор: в стриме отчётов одно событие, сообщение подтверждено.
func TestConsumer_RedeliveryKeepsSingleReportEvent(t *testing.T) {
	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	admin, err := natsDriver.Connect(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Drain() })
	adminJS, err := admin.JetStream()
	require.NoError(t, err)

	reportBefore, err := adminJS.StreamInfo("report_stream")
	require.NoError(t, err, "stand report_stream with dedup window must exist")

	marker := time.Now().UnixNano()
	subject := fmt.Sprintf("a5q.dedup.%d.session_result", marker)
	streamName := fmt.Sprintf("A5Q_DEDUP_%d", marker)

	_, err = adminJS.AddStream(&natsDriver.StreamConfig{
		Name:     streamName,
		Subjects: []string{subject},
		Storage:  natsDriver.MemoryStorage,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = adminJS.DeleteStream(streamName) })

	durable := fmt.Sprintf("a5q-dedup-consumer-%d", marker)
	_, err = adminJS.AddConsumer(streamName, &natsDriver.ConsumerConfig{
		Durable:       durable,
		FilterSubject: subject,
		AckPolicy:     natsDriver.AckExplicitPolicy,
	})
	require.NoError(t, err)

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	authClient := testdata.NewMockAuthClient(ctrl)
	authClient.EXPECT().GetLinkedUsers(gomock.Any(), "student-l1").Times(2).
		Return(&entities.LinkedMentorAndStudent{
			Mentor:  &entities.User{ID: "mentor-l1"},
			Student: &entities.User{ID: "student-l1", Fullname: "Student L1", GroupID: "group-l1"},
		}, nil)
	authClient.EXPECT().GetGroupTitleByID(gomock.Any(), "group-l1").Times(2).
		Return("Group L1", nil)
	questionClient := testdata.NewMockQuestionClient(ctrl)

	pub, err := toolkitpublisher.NewPublisher(upstream)
	require.NoError(t, err)
	broker, err := natsbroker.NewPublisher(pub)
	require.NoError(t, err)

	repr, err := representer.NewRepresenter()
	require.NoError(t, err)

	service, err := cases.NewReportingService(
		broker, repr, "html", authClient, questionClient, 1, 10, time.Second,
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = service.Stop() })

	consumer, err := natsconsumer.NewConsumer(service)
	require.NoError(t, err)

	var mu sync.Mutex
	deliveries := 0
	handler := func(msg *natsDriver.Msg) error {
		mu.Lock()
		deliveries++
		first := deliveries == 1
		mu.Unlock()

		err := consumer.HandleMessage(msg)
		if first {
			// Подтверждение потеряно после публикации: порт получает ошибку и
			// переносит доставку — отчёт уже в стриме.
			return errors.New("simulated ack loss after report publish")
		}
		return err
	}

	p, err := natsport.NewPort(natsport.Config{
		Conn:    upstream,
		Stream:  streamName,
		Durable: durable,
		Subject: subject,
	},
		natsport.WithType("reporting_nats_consumer_dedup_l1"),
		natsport.WithHandler(handler))
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	startErr := make(chan error, 1)
	go func() { startErr <- p.Start(ctx) }()
	t.Cleanup(func() { _ = p.Stop(context.Background()) })
	t.Cleanup(cancel)

	env, err := eventsv1.NewEnvelope(eventsv1.SessionCompletedEventType, eventsv1.SessionCompleted{
		UserID:    "student-l1",
		Topics:    []string{"topic-l1"},
		Questions: []eventsv1.Question{{QuestionID: "2", Subject: "2+2?"}},
		Answers:   []eventsv1.Answer{{QuestionID: "2", Selections: []string{"4"}}},
		Status:    eventsv1.StatusPassed,
		Score:     50,
	})
	require.NoError(t, err)
	data, err := eventsv1.Marshal(env)
	require.NoError(t, err)

	_, err = adminJS.Publish(subject, data)
	require.NoError(t, err)

	// Повторная доставка пришла: первая не подтверждена, вторая обработана.
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return deliveries == 2
	}, 30*time.Second, 100*time.Millisecond, "message must be redelivered after lost ack")

	require.Eventually(t, func() bool {
		info, err := adminJS.ConsumerInfo(streamName, durable)
		return err == nil && info.NumAckPending == 0 && info.NumPending == 0
	}, 15*time.Second, 100*time.Millisecond, "redelivered message must be acknowledged")

	mu.Lock()
	require.Equal(t, 2, deliveries, "exactly two deliveries: first unacked, second acked")
	mu.Unlock()

	reportAfter, err := adminJS.StreamInfo("report_stream")
	require.NoError(t, err)
	require.EqualValues(t, reportBefore.State.Msgs+1, reportAfter.State.Msgs,
		"report stream must keep a single report event for the redelivered message")

	cancel()

	select {
	case err := <-startErr:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("port did not stop after context cancellation")
	}
}
