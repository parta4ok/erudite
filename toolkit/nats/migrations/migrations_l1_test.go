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

// RD «Один отчёт на сообщение», серверная часть (D7): Apply к существующему
// стриму без окна дедупа ставит окно из миграции, повторный Apply проходит —
// up идемпотентен, предшествующего down не требуется.
func TestStreamMigration_ApplySetsDuplicatesWindow(t *testing.T) {
	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	conn, err := nats.Connect(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Drain() })
	js, err := conn.JetStream()
	require.NoError(t, err)

	marker := time.Now().UnixNano()
	streamName := fmt.Sprintf("K61_MIGRATION_%d", marker)
	subject := fmt.Sprintf("k61.migration.%d", marker)

	_, err = js.AddStream(&nats.StreamConfig{
		Name:     streamName,
		Subjects: []string{subject},
		MaxAge:   24 * time.Hour,
		Storage:  nats.FileStorage,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = js.DeleteStream(streamName) })

	before, err := js.StreamInfo(streamName)
	require.NoError(t, err)
	require.NotEqual(t, time.Hour, before.Config.Duplicates, "stream must be created without dedup window")

	m := migrations.NewStreamMigration("1_test_dedup", "test dedup", streamName, []string{subject})
	m.Duplicates = time.Hour

	ctx := context.TODO()
	require.NoError(t, m.Apply(ctx, js))

	after, err := js.StreamInfo(streamName)
	require.NoError(t, err)
	require.Equal(t, time.Hour, after.Config.Duplicates)

	require.NoError(t, m.Apply(ctx, js), "second Apply must pass on existing stream")
}

// RD «Один отчёт на сообщение»: «Подтверждение потеряно после публикации»,
// серверная часть: после миграции стенда report_stream имеет окно дедупа 7
// дней и окно не меньше срока хранения session_stream — инвариант D6, при
// равенстве проходит.
func TestReportStream_DedupWindowAfterMigration(t *testing.T) {
	upstream := os.Getenv("TEST_NATS_CONN")
	require.NotEmpty(t, upstream, "TEST_NATS_CONN is not set")

	conn, err := nats.Connect(upstream)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Drain() })
	js, err := conn.JetStream()
	require.NoError(t, err)

	report, err := js.StreamInfo("report_stream")
	require.NoError(t, err)
	require.Equal(t, 7*24*time.Hour, report.Config.Duplicates)

	session, err := js.StreamInfo("session_stream")
	require.NoError(t, err)
	require.GreaterOrEqual(t, report.Config.Duplicates, session.Config.MaxAge)
}
