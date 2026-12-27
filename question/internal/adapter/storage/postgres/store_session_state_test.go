//go:build KVS_TEST_L1

package postgres

import (
	"context"
	"os"
	"testing"

	cryptoprocessing "github.com/parta4ok/kvs/question/internal/adapter/generator/crypto_processing"
	"github.com/parta4ok/kvs/question/internal/entities"
	"github.com/parta4ok/kvs/question/internal/entities/testdata"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Инвариант D4: сессия сохраняется только в состояниях active и completed.
func TestStorage_StoreSessionInitState(t *testing.T) {
	db, err := NewStorage(os.Getenv("TEST_PG_CONN"))
	require.NoError(t, err)
	defer db.Close()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	session, err := entities.NewSession("12", []string{"Составные типы в Go"},
		cryptoprocessing.NewUint64Generator(), testdata.NewMockSessionStorage(ctrl))
	require.NoError(t, err)
	require.Equal(t, entities.InitState, session.GetStatus())

	err = db.StoreSession(context.Background(), session)
	require.Error(t, err, "init state must not be stored")
	require.ErrorIs(t, err, entities.ErrInvalidState)
}
