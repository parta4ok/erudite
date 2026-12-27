package command

import (
	"context"
	"testing"

	"github.com/parta4ok/kvs/auth/internal/cases/common/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"golang.org/x/crypto/bcrypt"
)

// The unknown-user branch must run one bcrypt comparison so its timing matches
// the wrong-password branch: the internal test sees the unexported dummyHash.
func TestSignInCommand_UnknownUser_DummyCompare(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	storage := testdata.NewMockStorage(ctrl)
	provider := testdata.NewMockJWTProvider(ctrl)
	hasher := testdata.NewMockHasher(ctrl)

	storage.EXPECT().GetUserByUsername(gomock.Any(), "unknown").Return(nil, errors.Wrap(entities.ErrNotFound, "not found"))
	hasher.EXPECT().IsHash(gomock.Any(), "password", dummyHash).Return(false, nil)

	command := NewSignInCommand(storage, provider, hasher, "unknown", "password")

	res, err := command.Exec(context.TODO())
	require.ErrorIs(t, err, entities.ErrInvalidPassword)
	require.Empty(t, res)
}

func TestDummyHash_ValidBcrypt(t *testing.T) {
	t.Parallel()

	err := bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte("another-password"))
	require.ErrorIs(t, err, bcrypt.ErrMismatchedHashAndPassword)
}
