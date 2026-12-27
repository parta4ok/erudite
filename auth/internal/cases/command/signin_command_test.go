package command_test

import (
	"context"
	"testing"

	"github.com/parta4ok/kvs/auth/internal/cases/command"
	"github.com/parta4ok/kvs/auth/internal/cases/common/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestSignInCommand_Exec(t *testing.T) {
	t.Parallel()

	type stage struct {
		GetUserByUsernameSettings func(ctx context.Context, t *testing.T, s *testdata.MockStorage, name string, user *entities.User, err error)
		GetUserByUsernameErr      error
		IsHashSettings            func(ctx context.Context, t *testing.T, h *testdata.MockHasher, reqPass, hashPass string, result bool, err error)
		IsHashErr                 error
		IsHashResult              bool
		GenerateSettings          func(ctx context.Context, t *testing.T, g *testdata.MockJWTProvider, user *entities.User, jwt string, err error)
		GenerateErr               error
	}

	tests := []struct {
		name    string
		stage   stage
		wantErr bool
		resErr  error
	}{
		{
			name: "1",
			stage: stage{
				GetUserByUsernameSettings: setGetUserByUsername,
				GetUserByUsernameErr:      errTest,
			},
			wantErr: true,
			resErr:  errTest,
		},
		{
			// Unknown user is indistinguishable from a wrong password (design D1, point 7).
			name: "unknown user",
			stage: stage{
				GetUserByUsernameSettings: setGetUserByUsername,
				GetUserByUsernameErr:      errors.Wrap(entities.ErrNotFound, "user not found"),
				IsHashSettings:            setIsHashDummyHash,
				IsHashResult:              false,
			},
			wantErr: true,
			resErr:  entities.ErrInvalidPassword,
		},
		{
			// The dummy comparison error does not change the response.
			name: "unknown user, IsHash error",
			stage: stage{
				GetUserByUsernameSettings: setGetUserByUsername,
				GetUserByUsernameErr:      errors.Wrap(entities.ErrNotFound, "user not found"),
				IsHashSettings:            setIsHashDummyHash,
				IsHashErr:                 errTest,
			},
			wantErr: true,
			resErr:  entities.ErrInvalidPassword,
		},
		{
			name: "2",
			stage: stage{
				GetUserByUsernameSettings: setGetUserByUsername,
				IsHashSettings:            setIsHash,
				IsHashResult:              false,
				IsHashErr:                 errTest,
			},
			wantErr: true,
			resErr:  errTest,
		},
		{
			name: "3",
			stage: stage{
				GetUserByUsernameSettings: setGetUserByUsername,
				IsHashSettings:            setIsHash,
				IsHashResult:              false,
			},
			wantErr: true,
			resErr:  entities.ErrInvalidPassword,
		},
		{
			name: "4",
			stage: stage{
				GetUserByUsernameSettings: setGetUserByUsername,
				IsHashSettings:            setIsHash,
				IsHashResult:              true,
				GenerateSettings:          setGenerate,
				GenerateErr:               errTest,
			},
			wantErr: true,
			resErr:  errTest,
		},
		{
			name: "5",
			stage: stage{
				GetUserByUsernameSettings: setGetUserByUsername,
				IsHashSettings:            setIsHash,
				IsHashResult:              true,
				GenerateSettings:          setGenerate,
			},
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			provider := testdata.NewMockJWTProvider(ctrl)
			storage := testdata.NewMockStorage(ctrl)
			hasher := testdata.NewMockHasher(ctrl)

			ctx := context.TODO()
			name := "testname"
			password := "testpassword"
			passwordHash := "testpasswordhash"

			jwt := "testjwt"

			user := &entities.User{
				ID:           "testID",
				Username:     name,
				PasswordHash: passwordHash,
				Rights:       []string{},
				Contacts:     map[string]string{},
			}

			if tc.stage.GetUserByUsernameSettings != nil {
				tc.stage.GetUserByUsernameSettings(ctx, it, storage, name, user, tc.stage.GetUserByUsernameErr)
			}

			if tc.stage.IsHashSettings != nil {
				tc.stage.IsHashSettings(ctx, it, hasher, password, passwordHash, tc.stage.IsHashResult, tc.stage.IsHashErr)
			}

			if tc.stage.GenerateSettings != nil {
				tc.stage.GenerateSettings(ctx, it, provider, user, jwt, tc.stage.GenerateErr)
			}

			command := command.NewSignInCommand(storage, provider, hasher, name, password)
			require.NotNil(t, command)

			res, err := command.Exec(ctx)
			if tc.wantErr {
				require.ErrorIs(it, err, tc.resErr)
				require.Empty(it, res)
				return
			}
			require.NoError(it, err)
			require.Equal(it, jwt, res)
		})
	}
}

// The username is required: a request with only the old `login` field reaches the
// command with an empty username (spec "Запрос только со старым полем на входе").
func TestSignInCommand_Exec_EmptyUsername(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	// Storage is not queried.
	storage := testdata.NewMockStorage(ctrl)

	command := command.NewSignInCommand(storage, testdata.NewMockJWTProvider(ctrl),
		testdata.NewMockHasher(ctrl), "", "")

	res, err := command.Exec(context.TODO())
	require.ErrorIs(t, err, entities.ErrInvalidParam)
	require.Empty(t, res)
}

// 50a.1: неверный пароль при err == nil от IsHash — сообщение ошибки не несёт
// артефакт форматирования nil («<nil>»).
func TestSignInCommand_Exec_WrongPasswordMessage(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	storage := testdata.NewMockStorage(ctrl)
	provider := testdata.NewMockJWTProvider(ctrl)
	hasher := testdata.NewMockHasher(ctrl)

	name := "testname"
	password := "testpassword"
	user := &entities.User{
		ID:           "testID",
		Username:     name,
		PasswordHash: "testpasswordhash",
		Rights:       []string{},
		Contacts:     map[string]string{},
	}

	storage.EXPECT().GetUserByUsername(gomock.Any(), name).Return(user, nil)
	hasher.EXPECT().IsHash(gomock.Any(), password, user.PasswordHash).Return(false, nil)

	command := command.NewSignInCommand(storage, provider, hasher, name, password)

	res, err := command.Exec(context.TODO())
	require.ErrorIs(t, err, entities.ErrInvalidPassword)
	require.Empty(t, res)
	require.Equal(t, "approvePassword failure: invalid password", err.Error())
}

func setGetUserByUsername(ctx context.Context, t *testing.T, s *testdata.MockStorage, name string, user *entities.User, err error) {
	t.Helper()

	s.EXPECT().GetUserByUsername(ctx, name).Return(user, err)
}

func setIsHash(ctx context.Context, t *testing.T, h *testdata.MockHasher, reqPass, hashPass string, result bool, err error) {
	t.Helper()

	h.EXPECT().IsHash(ctx, reqPass, hashPass).Return(result, err)
}

// The unknown-user branch compares against the unexported dummyHash: the hash
// argument is matched loosely.
func setIsHashDummyHash(ctx context.Context, t *testing.T, h *testdata.MockHasher, reqPass, _ string, result bool, err error) {
	t.Helper()

	h.EXPECT().IsHash(ctx, reqPass, gomock.Any()).Return(result, err)
}

func setGenerate(ctx context.Context, t *testing.T, g *testdata.MockJWTProvider, user *entities.User, jwt string, err error) {
	t.Helper()

	g.EXPECT().Generate(user).Return(jwt, err)
}
