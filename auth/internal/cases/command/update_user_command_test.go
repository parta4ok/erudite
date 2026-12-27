package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/parta4ok/kvs/auth/internal/cases/command"
	"github.com/parta4ok/kvs/auth/internal/cases/common/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	ErrTest = errors.New("test error")
)

func TestUpdateUserCommand_Exec(t *testing.T) {
	t.Parallel()

	type fields struct {
		password          *string
		rights            *[]string
		hashStageSettings func(ctx context.Context, t *testing.T, hasher *testdata.MockHasher, pass string, hash string, err error)
		hashStageErr      error
		updateSettings    func(ctx context.Context, t *testing.T, storage *testdata.MockStorage, user *entities.UserUpdate, err error)
		updateErr         error
	}
	tests := []struct {
		name    string
		fields  fields
		wantErr bool
		resErr  error
	}{
		{
			name: "changed pass hash err",
			fields: fields{
				password:          ptr(uuid.NewString()),
				hashStageSettings: setHashStage,
				hashStageErr:      ErrTest,
			},
			wantErr: true,
			resErr:  ErrTest,
		},
		{
			name: "changed pass and then update err",
			fields: fields{
				password:          ptr(uuid.NewString()),
				hashStageSettings: setHashStage,
				updateSettings:    setUpdate,
				updateErr:         ErrTest,
			},
			wantErr: true,
			resErr:  ErrTest,
		},
		{
			name: "update last admin",
			fields: fields{
				updateSettings: setUpdate,
				updateErr:      entities.ErrInvalidState,
			},
			wantErr: true,
			resErr:  entities.ErrInvalidState,
		},
		{
			name: "changed pass and then update",
			fields: fields{
				password:          ptr(uuid.NewString()),
				hashStageSettings: setHashStage,
				updateSettings:    setUpdate,
			},
			wantErr: false,
		},
		{
			name: "update",
			fields: fields{
				updateSettings: setUpdate,
			},
			wantErr: false,
		},
		{
			name: "unknown right",
			fields: fields{
				rights: ptr([]string{"student", "superuser"}),
			},
			wantErr: true,
			resErr:  entities.ErrInvalidParam,
		},
		{
			name: "short password",
			fields: fields{
				password: ptr("1234567"),
			},
			wantErr: true,
			resErr:  entities.ErrUnprocessableEntity,
		},
		{
			name: "empty password",
			fields: fields{
				password: ptr(""),
			},
			wantErr: true,
			resErr:  entities.ErrUnprocessableEntity,
		},
		{
			name: "known rights",
			fields: fields{
				rights:         ptr([]string{"student", "unlimited_sessions"}),
				updateSettings: setUpdate,
			},
			wantErr: false,
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(func() {
				ctrl.Finish()
			})

			ctx := context.TODO()
			storage := testdata.NewMockStorage(ctrl)
			hasher := testdata.NewMockHasher(ctrl)
			updatedUser := &entities.UserUpdate{
				ID:      uuid.NewString(),
				GroupID: ptr(uuid.NewString()),
			}

			if tc.fields.password != nil {
				updatedUser.PasswordHash = tc.fields.password
			}

			if tc.fields.rights != nil {
				updatedUser.Rights = tc.fields.rights
			}

			if tc.fields.hashStageSettings != nil {
				tc.fields.hashStageSettings(ctx, it, hasher, *updatedUser.PasswordHash, uuid.NewString(), tc.fields.hashStageErr)
			}

			if tc.fields.updateSettings != nil {
				tc.fields.updateSettings(ctx, it, storage, updatedUser, tc.fields.updateErr)
			}

			command := command.NewUpdateUserCommand(storage, hasher, rightsVocabulary, updatedUser)
			require.NotNil(it, command)

			result, err := command.Exec(ctx)
			if tc.wantErr {
				require.Empty(it, result)
				require.ErrorIs(it, err, tc.resErr)
				return
			}
			require.NoError(it, err)
			require.Equal(it, updatedUser.ID, result)
		})
	}
}

func setHashStage(ctx context.Context, t *testing.T, hasher *testdata.MockHasher, pass string, hash string, err error) {
	t.Helper()

	hasher.EXPECT().Hash(ctx, pass).Return(hash, err)
}

func setUpdate(ctx context.Context, t *testing.T, storage *testdata.MockStorage, user *entities.UserUpdate, err error) {
	t.Helper()

	storage.EXPECT().UpdateUser(ctx, user, "admin").Return(err)
}

func ptr[T any](v T) *T {
	return &v
}
