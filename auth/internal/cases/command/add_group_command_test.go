package command_test

import (
	"context"
	"testing"

	"github.com/parta4ok/kvs/auth/internal/cases/command"
	"github.com/parta4ok/kvs/auth/internal/cases/common/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestAddGroupCommand_Exec(t *testing.T) {
	t.Parallel()

	type stage struct {
		GetUserByIDSettings func(ctx context.Context, t *testing.T, s *testdata.MockStorage, userID string, user *entities.User, err error)
		GenerateSettings    func(ctx context.Context, t *testing.T, g *testdata.MockIDGenerator, id string, err error)
		AddGroupSettings    func(ctx context.Context, t *testing.T, s *testdata.MockStorage, gid, title, linkedID string, err error)
		GetUserByIDErr      error
		GenerateErr         error
		AddGroupErr         error
	}

	tests := []struct {
		name         string
		stage        stage
		mentorRights []string
		wantErr      bool
		resErr       error
	}{
		{
			name: "1",
			stage: stage{
				GetUserByIDSettings: setGetUserByID,
				GenerateSettings:    setGenerateID,
				GenerateErr:         errTest,
			},
			wantErr: true,
			resErr:  errTest,
		},
		{
			name: "2",
			stage: stage{
				GetUserByIDSettings: setGetUserByID,
				GenerateSettings:    setGenerateID,
				AddGroupSettings:    setAddGroup,
				AddGroupErr:         errTest,
			},
			wantErr: true,
			resErr:  errTest,
		},
		{
			name: "3",
			stage: stage{
				GetUserByIDSettings: setGetUserByID,
				GenerateSettings:    setGenerateID,
				AddGroupSettings:    setAddGroup,
			},
		},
		{
			name: "4",
			stage: stage{
				GetUserByIDSettings: setGetUserByID,
				GetUserByIDErr:      entities.ErrNotFound,
			},
			wantErr: true,
			resErr:  entities.ErrNotFound,
		},
		{
			name: "5",
			stage: stage{
				GetUserByIDSettings: setGetUserByID,
			},
			mentorRights: []string{"student"},
			wantErr:      true,
			resErr:       entities.ErrUnprocessableEntity,
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			storage := testdata.NewMockStorage(ctrl)
			generator := testdata.NewMockIDGenerator(ctrl)
			ctx := context.TODO()
			title := "test-title"
			linkedID := "linked-id"
			generatedID := "generated-id"

			mentorRights := tc.mentorRights
			if mentorRights == nil {
				mentorRights = []string{"mentor"}
			}
			mentor := &entities.User{ID: linkedID, Rights: mentorRights}

			if tc.stage.GetUserByIDSettings != nil {
				tc.stage.GetUserByIDSettings(ctx, it, storage, mentor.ID, mentor, tc.stage.GetUserByIDErr)
			}

			if tc.stage.GenerateSettings != nil {
				tc.stage.GenerateSettings(ctx, it, generator, generatedID, tc.stage.GenerateErr)
			}

			if tc.stage.AddGroupSettings != nil {
				tc.stage.AddGroupSettings(ctx, it, storage, generatedID, title, linkedID, tc.stage.AddGroupErr)
			}

			command := command.NewAddGroupCommand(storage, generator, rightsVocabulary, title, linkedID)
			require.NotNil(it, command)

			res, err := command.Exec(ctx)
			if tc.wantErr {
				require.ErrorIs(it, err, tc.resErr)
				require.Empty(it, res)
				return
			}

			require.NoError(it, err)
			require.Equal(it, generatedID, res)
		})
	}
}

func setAddGroup(ctx context.Context, t *testing.T, s *testdata.MockStorage, gid, title, linkedID string, err error) {
	t.Helper()
	s.EXPECT().AddGroup(ctx, gid, title, linkedID).Return(err)
}
