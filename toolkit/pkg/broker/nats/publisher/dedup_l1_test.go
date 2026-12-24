//go:build KVS_TEST_L1

package publisher

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// RD «Один отчёт на сообщение»: «Подтверждение потеряно после публикации»
// (D6, серверная часть ключа): повторная публикация с тем же ключом в стриме
// с окном дедупа не ошибается и не создаёт второго сообщения, сервер отвечает
// duplicate: true.
func TestPublish_DuplicateKeyDeduplicatedByStream(t *testing.T) {
	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	admin, err := nats.Connect(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Drain() })

	adminJS, err := admin.JetStream()
	require.NoError(t, err)

	uniq := time.Now().UnixNano()
	subject := fmt.Sprintf("dedup.publisher.%d", uniq)
	stream := fmt.Sprintf("dedup_publisher_stream_%d", uniq)

	_, err = adminJS.AddStream(&nats.StreamConfig{
		Name:       stream,
		Subjects:   []string{subject},
		MaxAge:     24 * time.Hour,
		Duplicates: time.Hour,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = adminJS.DeleteStream(stream) })

	pub, err := NewPublisher(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { pub.nc.Close() })

	ctx := context.Background()
	key := fmt.Sprintf("session_stream#%d@1735046400", uniq)
	payload := []byte(`{"probe":"dedup"}`)

	require.NoError(t, pub.Publish(ctx, subject, payload, WithMsgID(key)))
	require.NoError(t, pub.Publish(ctx, subject, payload, WithMsgID(key)),
		"repeat publish with the same key must not fail")

	info, err := adminJS.StreamInfo(stream)
	require.NoError(t, err)
	require.EqualValues(t, 1, info.State.Msgs, "stream must keep a single message")

	ack, err := adminJS.Publish(subject, payload, nats.MsgId(key))
	require.NoError(t, err)
	require.True(t, ack.Duplicate, "server must report the repeated key as duplicate")
}
