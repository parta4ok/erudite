package command_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parta4ok/kvs/auth/internal/cases/command"
	"github.com/parta4ok/kvs/auth/internal/cases/common/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
)

func TestDeleteUserCommand_Exec(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ctx := context.TODO()
	mockStorage := testdata.NewMockStorage(ctrl)
	userID := "some-uid"

	type stage struct {
		RemoveUserSettings func(ctx context.Context, t *testing.T, s *testdata.MockStorage, userID string, err error)
		RemoveUserErr      error
	}

	tests := []struct {
		name    string
		stage   stage
		wantErr bool
		resErr  error
	}{
		{
			name: "RemoveUser returns error",
			stage: stage{
				RemoveUserSettings: setRemoveUser,
				RemoveUserErr:      entities.ErrNotFound,
			},
			wantErr: true,
			resErr:  entities.ErrNotFound,
		},
		{
			name: "RemoveUser last admin",
			stage: stage{
				RemoveUserSettings: setRemoveUser,
				RemoveUserErr:      entities.ErrInvalidState,
			},
			wantErr: true,
			resErr:  entities.ErrInvalidState,
		},
		{
			name: "RemoveUser success",
			stage: stage{
				RemoveUserSettings: setRemoveUser,
			},
			wantErr: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if tc.stage.RemoveUserSettings != nil {
				tc.stage.RemoveUserSettings(ctx, t, mockStorage, userID, tc.stage.RemoveUserErr)
			}
			cmd := command.NewDeleteUserCommand(mockStorage, rightsVocabulary, userID)
			require.NotNil(t, cmd)

			res, err := cmd.Exec(ctx)
			if tc.wantErr {
				require.ErrorIs(t, err, tc.resErr)
				require.Empty(t, res)
				return
			}
			require.NoError(t, err)
			require.Equal(t, struct{}{}, res)
		})
	}
}

func setRemoveUser(ctx context.Context, t *testing.T, s *testdata.MockStorage, userID string, err error) {
	t.Helper()

	s.EXPECT().RemoveUser(ctx, userID, "admin").Return(err)
}
