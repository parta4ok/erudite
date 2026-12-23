//go:build KVS_TEST_L1

package postgres_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// SH «Readiness»: «Все проверки успешны» / «База данных недоступна» —
// postgres.Storage в question: готов при живом пуле, ошибка после Close (D7).
func TestStorage_Ready(t *testing.T) {
	db := makeDB(t)

	ctx := context.TODO()

	require.NoError(t, db.Ready(ctx))

	db.Close()
	require.Error(t, db.Ready(ctx))
}
