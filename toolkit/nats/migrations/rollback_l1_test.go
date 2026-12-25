//go:build KVS_TEST_L1

package migrations_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/toolkit/nats/migrations"
	"github.com/stretchr/testify/require"
)

// 87l: откат потребителя по отсутствующему стриму и повторный откат после
// отката падали «stream not found»: DeleteConsumer для отсутствующего стрима
// возвращает ErrStreamNotFound, который откат не терпел. Отсутствующий стрим
// включает отсутствие потребителя — откат идемпотентен.
func TestRollback_ToleratesMissingObjects(t *testing.T) {
	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	conn, err := nats.Connect(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Drain() })
	js, err := conn.JetStream()
	require.NoError(t, err)

	marker := time.Now().UnixNano()

	missing := migrations.NewConsumerMigration(
		"1_missing_consumer", "missing consumer",
		fmt.Sprintf("k87l_missing_stream_%d", marker), "k87l-missing-consumer")
	require.NoError(t, missing.Rollback(context.TODO(), js),
		"consumer rollback on missing stream must not fail")

	streamName := fmt.Sprintf("k87l_stream_%d", marker)
	subject := fmt.Sprintf("k87l.%d", marker)
	stream := migrations.NewStreamMigration("2_stream", "stream", streamName, []string{subject})
	consumer := migrations.NewConsumerMigration("3_consumer", "consumer", streamName, "k87l-consumer")
	consumer.ConsumerConfig.FilterSubject = subject
	consumer.ConsumerConfig.AckPolicy = nats.AckExplicitPolicy
	consumer.ConsumerConfig.Durable = "k87l-consumer"

	runner := migrations.NewMigrationRunner(js)
	runner.AddMigrations(stream, consumer)

	ctx := context.TODO()
	require.NoError(t, runner.RunMigrations(ctx))
	require.NoError(t, runner.RollbackMigrations(ctx))
	require.NoError(t, runner.RollbackMigrations(ctx), "second rollback must be idempotent")

	_, err = js.StreamInfo(streamName)
	require.ErrorIs(t, err, nats.ErrStreamNotFound)
}
