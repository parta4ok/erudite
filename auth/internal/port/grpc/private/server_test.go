package private_test

import (
	"context"
	"testing"

	"github.com/golang/mock/gomock"
	authv1 "github.com/parta4ok/kvs/api/grpc/v1"
	"github.com/parta4ok/kvs/auth/internal/entities"
	entitiestestdata "github.com/parta4ok/kvs/auth/internal/entities/testdata"
	private "github.com/parta4ok/kvs/auth/internal/port/grpc/private"
	porttestdata "github.com/parta4ok/kvs/auth/internal/port/testdata"
	"github.com/stretchr/testify/require"
)

func TestAuthService_GetLinkedUsers(t *testing.T) {
	t.Parallel()

	student := &entities.User{
		ID:       "student-id",
		Username: "student@kvs.ru",
		FullName: "Student",
		Rights:   []string{"student"},
		Contacts: map[string]string{"email": "student@kvs.ru"},
		GroupID:  "group-id",
	}
	mentor := &entities.User{
		ID:       "mentor-id",
		Username: "mentor@kvs.ru",
		FullName: "Mentor",
		Rights:   []string{"mentor"},
		Contacts: map[string]string{"email": "mentor@kvs.ru"},
	}

	wantStudent := &authv1.UserInfo{
		Id:       student.ID,
		Username: student.Username,
		Fullname: student.FullName,
		Rights:   student.Rights,
		Contacts: student.Contacts,
		GroupId:  student.GroupID,
	}
	wantMentor := &authv1.UserInfo{
		Id:       mentor.ID,
		Username: mentor.Username,
		Fullname: mentor.FullName,
		Rights:   mentor.Rights,
		Contacts: mentor.Contacts,
		GroupId:  mentor.GroupID,
	}

	tests := []struct {
		name          string
		recipient     *entities.User
		wantRecipient *authv1.UserInfo
	}{
		{
			name:          "student with mentor",
			recipient:     mentor,
			wantRecipient: wantMentor,
		},
		{
			name:          "student without mentor",
			recipient:     nil,
			wantRecipient: nil,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			factory := porttestdata.NewMockCommandFactory(ctrl)
			command := entitiestestdata.NewMockCommand(ctrl)

			command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
				Success: true,
				Payload: &entities.LinkedUsers{Student: student, Recipient: tc.recipient},
			}, nil)

			factory.EXPECT().NewGetLinkedUsersCommand(student.ID).Return(command)

			svc, err := private.New(private.WithFactory(factory))
			require.NoError(it, err)

			resp, err := svc.GetLinkedUsers(context.Background(), &authv1.LinkedID{LinkedID: student.ID})

			require.NoError(it, err)
			require.Equal(it, wantStudent, resp.GetStudent())
			require.Equal(it, tc.wantRecipient, resp.GetRecipient())
			require.Empty(it, resp.GetError().GetMessage())
		})
	}
}

func TestAuthService_GetMentorGroups_NoGroups(t *testing.T) {
	t.Parallel()

	mentorID := "mentor-id"

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	factory := porttestdata.NewMockCommandFactory(ctrl)
	command := entitiestestdata.NewMockCommand(ctrl)

	command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
		Success: true,
		Payload: []*entities.Group{},
	}, nil)

	factory.EXPECT().NewGetMentorGroupsCommand(mentorID).Return(command)

	svc, err := private.New(private.WithFactory(factory))
	require.NoError(t, err)

	resp, err := svc.GetMentorGroups(context.Background(), &authv1.MentorID{MentorID: mentorID})

	require.NoError(t, err)
	require.Empty(t, resp.GetGroups())
	require.Empty(t, resp.GetError())
}
