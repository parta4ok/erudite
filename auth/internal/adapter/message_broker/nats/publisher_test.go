//go:build KVS_TEST_L1

package nats_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	natsDriver "github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/auth/internal/adapter/message_broker/nats"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/broker/nats/publisher"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	"github.com/stretchr/testify/require"
)

// report_stream создаётся миграциями NATS (toolkit/nats/migrations/cmd) и
// захватывает субъекты report.>, событие регистрации публикуется именно туда.
const reportStream = "report_stream"

// study_platform-qey: издатель события динамической регистрации не журналирует
// код регистрации (исторически payload уходил в JSON base64-формой — ассерт
// остаётся) и контакты получателя. Ожидание: в журнале нет ни кода, ни
// контактов; событие уходит в NATS конвертом events/v1 и читается контрактом.
func TestSendEvent_NoRegistrationSecretsInLog(t *testing.T) {
	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	// Издатель пишет через slog по умолчанию — перехватываем записи в буфер
	// (JSON — боевой формат журнала), после теста возвращаем прежний логгер.
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	admin, err := natsDriver.Connect(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Drain() })
	adminJS, err := admin.JetStream()
	require.NoError(t, err)

	_, err = adminJS.StreamInfo(reportStream)
	require.NoError(t, err,
		"%s is missing: run NATS migrations before L1 tests", reportStream)

	// Уникальный durable-потребитель с DeliverNew: читает только событие,
	// опубликованное этим тестом, и не мешает постоянному report-consumer.
	durable := fmt.Sprintf("qey_publisher_durable_%d", time.Now().UnixNano())
	_, err = adminJS.AddConsumer(reportStream, &natsDriver.ConsumerConfig{
		Durable:       durable,
		FilterSubject: entities.NotificationAboutShortPassword.String(),
		DeliverPolicy: natsDriver.DeliverNewPolicy,
		AckPolicy:     natsDriver.AckExplicitPolicy,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = adminJS.DeleteConsumer(reportStream, durable) })

	sub, err := adminJS.PullSubscribe(
		entities.NotificationAboutShortPassword.String(), durable)
	require.NoError(t, err)

	pub, err := publisher.NewPublisher(upstream)
	require.NoError(t, err)
	// У toolkit-публикатора нет метода закрытия — соединение живёт до конца
	// тестового процесса.
	authPub, err := nats.NewPublisher(pub)
	require.NoError(t, err)

	code := "0421"
	// У динамического пользователя контакт совпадает с userID
	// (entities.NewDynamicUser) — одно и то же значение не должно попасть в журнал.
	recipient, err := entities.NewDynamicUser("qey-secret-recipient", "email")
	require.NoError(t, err)

	event, err := entities.NewBaseEvent(
		entities.NotificationAboutShortPassword, []byte(code), recipient)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	require.NoError(t, authPub.SendEvent(ctx, event))

	// EC «Событие динамической регистрации»: «Код регистрации доставляется» —
	// тело читается контрактом.
	msgs, err := sub.Fetch(1, natsDriver.MaxWait(10*time.Second))
	require.NoError(t, err)
	require.Len(t, msgs, 1, "event must reach NATS")
	require.Equal(t, eventsv1.ReportShortPasswordSubject, msgs[0].Subject)

	env, err := eventsv1.Unmarshal(msgs[0].Data)
	require.NoError(t, err)
	require.Equal(t, eventsv1.DynamicRegistrationStartedEventType, env.EventType)

	registration, err := env.DynamicRegistrationStarted()
	require.NoError(t, err)
	require.Equal(t, &eventsv1.DynamicRegistrationStarted{
		Content: code,
		Recipient: eventsv1.Recipient{
			ID:       recipient.UserID,
			Contacts: recipient.Contacts,
		},
	}, registration)

	logOut := logBuf.String()
	require.NotContains(t, logOut, code,
		"registration code must not appear in logs")
	require.NotContains(t, logOut, base64.StdEncoding.EncodeToString([]byte(code)),
		"registration code must not appear in logs (base64 form)")
	require.NotContains(t, logOut, recipient.UserID,
		"recipient contacts must not appear in logs")
}
