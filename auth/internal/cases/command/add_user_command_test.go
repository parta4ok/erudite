package command_test

import (
	"context"
	"testing"

	"github.com/parta4ok/kvs/auth/internal/cases/command"
	"go.uber.org/mock/gomock"

	"github.com/parta4ok/kvs/auth/internal/cases/common/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/stretchr/testify/require"
)

var rightsVocabulary = command.RightsVocabulary{Rights: []string{"admin", "mentor", "student", "unlimited_sessions"}, Admin: "admin", Mentor: "mentor"}

func TestAddUserCommand_Exec(t *testing.T) {
	t.Parallel()

	type stage struct {
		HashSettings      func(ctx context.Context, t *testing.T, h *testdata.MockHasher, password string, hash string, err error)
		GenerateSettings  func(ctx context.Context, t *testing.T, g *testdata.MockIDGenerator, id string, err error)
		StoreUserSettings func(ctx context.Context, t *testing.T, s *testdata.MockStorage, user *entities.User, err error)
		GenerateErr       error
		HashErr           error
		StoreUserErr      error
	}

	tests := []struct {
		name     string
		stage    stage
		rights   []string
		password string
		wantErr  bool
		resErr   error
	}{
		{
			name: "1",
			stage: stage{
				GenerateSettings: setGenerateID,
				GenerateErr:      errTest,
			},
			wantErr: true,
			resErr:  errTest,
		},
		{
			name: "2",
			stage: stage{
				GenerateSettings: setGenerateID,
				HashSettings:     setHash,
				HashErr:          errTest,
			},
			wantErr: true,
			resErr:  errTest,
		},
		{
			name: "3",
			stage: stage{
				GenerateSettings:  setGenerateID,
				HashSettings:      setHash,
				StoreUserSettings: setStoreUser,
				StoreUserErr:      errTest,
			},
			wantErr: true,
			resErr:  errTest,
		},
		{
			name: "4",
			stage: stage{
				GenerateSettings:  setGenerateID,
				HashSettings:      setHash,
				StoreUserSettings: setStoreUser,
			},
		},
		{
			name:    "unknown right",
			rights:  []string{"student", "superuser"},
			wantErr: true,
			resErr:  entities.ErrInvalidParam,
		},
		{
			name:     "short password",
			password: "abcdefg",
			wantErr:  true,
			resErr:   entities.ErrUnprocessableEntity,
		},
		{
			name: "known rights",
			stage: stage{
				GenerateSettings:  setGenerateID,
				HashSettings:      setHash,
				StoreUserSettings: setStoreUser,
			},
			rights: []string{"student", "unlimited_sessions"},
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			storage := testdata.NewMockStorage(ctrl)
			hasher := testdata.NewMockHasher(ctrl)
			generator := testdata.NewMockIDGenerator(ctrl)

			ctx := context.TODO()
			login := "testuser"
			password := tc.password
			if password == "" {
				password = "testpass"
			}
			rights := tc.rights
			if rights == nil {
				rights = []string{"admin"}
			}
			contacts := map[string]string{"email": "test@test.com"}

			inputUser := &entities.User{
				Username:     login,
				PasswordHash: password,
				Rights:       rights,
				Contacts:     contacts,
			}

			expectedUser := &entities.User{
				ID:           "new-id",
				Username:     login,
				PasswordHash: "hashed-pass",
				Rights:       rights,
				Contacts:     contacts,
			}

			if tc.stage.HashSettings != nil {
				tc.stage.HashSettings(ctx, it, hasher, password, "hashed-pass", tc.stage.HashErr)
			}

			if tc.stage.GenerateSettings != nil {
				tc.stage.GenerateSettings(ctx, it, generator, "new-id", tc.stage.GenerateErr)
			}

			if tc.stage.StoreUserSettings != nil {
				tc.stage.StoreUserSettings(ctx, it, storage, expectedUser, tc.stage.StoreUserErr)
			}

			command := command.NewAddUserCommand(storage, hasher, generator, rightsVocabulary, inputUser)
			require.NotNil(it, command)

			res, err := command.Exec(ctx)
			if tc.wantErr {
				require.ErrorIs(it, err, tc.resErr)
				require.Empty(it, res)
				return
			}

			require.NoError(it, err)
			require.Equal(it, expectedUser.ID, res)
		})
	}
}

func setHash(ctx context.Context, t *testing.T, h *testdata.MockHasher, password string, hash string, err error) {
	t.Helper()

	h.EXPECT().Hash(ctx, password).Return(hash, err)
}

func setGenerateID(ctx context.Context, t *testing.T, g *testdata.MockIDGenerator, id string, err error) {
	t.Helper()

	g.EXPECT().Generate(ctx).Return(id, err)
}

func setStoreUser(ctx context.Context, t *testing.T, s *testdata.MockStorage, user *entities.User, err error) {
	t.Helper()
	s.EXPECT().StoreUser(ctx, user).Return(err)
}
