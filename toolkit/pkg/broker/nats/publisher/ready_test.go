//go:build KVS_TEST_L1

package publisher

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// SH «Readiness»: «Все проверки успешны» / «Брокер недоступна» — публикатор:
// готов при живом соединении, ошибка при закрытом (D7, таблица L1 «Швов для
// тестов»). Поле nc заполнено NewPublisher (4.2); закрытие — изнутри пакета.
func TestPublisher_Ready(t *testing.T) {
	pub, err := NewPublisher(os.Getenv("TEST_NATS_CONN"))
	require.NoError(t, err)

	ctx := context.TODO()

	require.NoError(t, pub.Ready(ctx))

	pub.nc.Close()
	require.Error(t, pub.Ready(ctx))
}
