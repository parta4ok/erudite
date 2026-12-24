//go:build KVS_TEST_L1

package nats

import (
	"context"
	"os"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// SH «Readiness»: «Все проверки успешны» / «Брокер недоступна» — порт
// потребителя: до Start ошибка без инфраструктуры; живое соединение — готов,
// закрытое — ошибка (D7, таблица L1 «Швов для тестов»). Подготовка состояния
// через p.nc.Store(nc) — шов из design.md, проверяется поведение Ready.
func TestPort_Ready(t *testing.T) {
	natsUrl := os.Getenv("TEST_NATS_CONN")

	ctx := context.TODO()

	p, err := NewPort(Config{
		Conn:    natsUrl,
		Stream:  "ready_probe_stream",
		Durable: "ready_probe_durable",
		Subject: "ready.probe",
	}, WithHandler(func(_ *nats.Msg) error { return nil }))
	require.NoError(t, err)

	// До Start соединения нет — NewPort не подключается, инфраструктура не нужна.
	require.Error(t, p.Ready(ctx))

	nc, err := nats.Connect(natsUrl)
	require.NoError(t, err)
	p.nc.Store(nc)

	require.NoError(t, p.Ready(ctx))

	nc.Close()
	require.Error(t, p.Ready(ctx))
}
