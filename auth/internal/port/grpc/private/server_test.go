package private_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	authv1 "github.com/parta4ok/kvs/api/grpc/v1"
	casetestdata "github.com/parta4ok/kvs/auth/internal/cases/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	entitiestestdata "github.com/parta4ok/kvs/auth/internal/entities/testdata"
	private "github.com/parta4ok/kvs/auth/internal/port/grpc/private"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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

			factory := casetestdata.NewMockCommandFactory(ctrl)
			command := entitiestestdata.NewMockCommand[*entities.LinkedUsers](ctrl)

			command.EXPECT().Exec(gomock.Any()).Return(&entities.LinkedUsers{Student: student, Recipient: tc.recipient}, nil)

			factory.EXPECT().NewGetLinkedUsersCommand(student.ID).Return(command)

			svc, err := private.New(private.WithFactory(factory))
			require.NoError(it, err)

			resp, err := svc.GetLinkedUsers(context.Background(),
				&authv1.GetLinkedUsersRequest{StudentId: student.ID})

			require.NoError(it, err)
			require.Equal(it, wantStudent, resp.GetStudent())
			require.Equal(it, tc.wantRecipient, resp.GetRecipient())
		})
	}
}

func TestAuthService_GetMentorGroups_NoGroups(t *testing.T) {
	t.Parallel()

	mentorID := "mentor-id"

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	factory := casetestdata.NewMockCommandFactory(ctrl)
	command := entitiestestdata.NewMockCommand[[]*entities.Group](ctrl)

	command.EXPECT().Exec(gomock.Any()).Return([]*entities.Group{}, nil)

	factory.EXPECT().NewGetMentorGroupsCommand(mentorID).Return(command)

	svc, err := private.New(private.WithFactory(factory))
	require.NoError(t, err)

	resp, err := svc.GetMentorGroups(context.Background(),
		&authv1.GetMentorGroupsRequest{MentorId: mentorID})

	require.NoError(t, err)
	require.Empty(t, resp.GetGroups())
}

func TestAuthService_GetMentorGroups_StudentUsername(t *testing.T) {
	t.Parallel()

	mentorID := "mentor-id"

	group := entities.NewGroup("group-id", "Group 1")
	group.AddStudents([]*entities.Student{
		entities.NewStudent("student-id", "student@kvs.ru", "Student"),
	})

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	factory := casetestdata.NewMockCommandFactory(ctrl)
	command := entitiestestdata.NewMockCommand[[]*entities.Group](ctrl)

	command.EXPECT().Exec(gomock.Any()).Return([]*entities.Group{group}, nil)

	factory.EXPECT().NewGetMentorGroupsCommand(mentorID).Return(command)

	svc, err := private.New(private.WithFactory(factory))
	require.NoError(t, err)

	resp, err := svc.GetMentorGroups(context.Background(),
		&authv1.GetMentorGroupsRequest{MentorId: mentorID})

	require.NoError(t, err)
	require.Len(t, resp.GetGroups(), 1)
	require.Equal(t, []*authv1.Student{
		{Id: "student-id", Username: "student@kvs.ru", Fullname: "Student"},
	}, resp.GetGroups()[0].GetStudents())
}

// captureLogs подменяет slog.Default текстовым обработчиком и возвращает накопленный лог.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	logs := &bytes.Buffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	return logs
}

// 50a.5: имя в записи журнала соответствует вызванному методу, не соседнему.
func TestAuthService_GetMentorGroups_LogName(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	mentorID := "mentor-id"

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	factory := casetestdata.NewMockCommandFactory(ctrl)
	command := entitiestestdata.NewMockCommand[[]*entities.Group](ctrl)

	command.EXPECT().Exec(gomock.Any()).Return([]*entities.Group{}, nil)

	factory.EXPECT().NewGetMentorGroupsCommand(mentorID).Return(command)

	svc, err := private.New(private.WithFactory(factory))
	require.NoError(t, err)

	resp, err := svc.GetMentorGroups(context.Background(),
		&authv1.GetMentorGroupsRequest{MentorId: mentorID})

	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Contains(t, logs.String(), "GetMentorGroups started")
	require.NotContains(t, logs.String(), "GetLinkedUser started")
}

// Имя в записи журнала соответствует вызванному методу — GetLinkedUsers.
func TestAuthService_GetLinkedUsers_LogName(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	studentID := "student-id"

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	factory := casetestdata.NewMockCommandFactory(ctrl)
	command := entitiestestdata.NewMockCommand[*entities.LinkedUsers](ctrl)

	command.EXPECT().Exec(gomock.Any()).Return(&entities.LinkedUsers{Student: &entities.User{ID: studentID}}, nil)

	factory.EXPECT().NewGetLinkedUsersCommand(studentID).Return(command)

	svc, err := private.New(private.WithFactory(factory))
	require.NoError(t, err)

	resp, err := svc.GetLinkedUsers(context.Background(),
		&authv1.GetLinkedUsersRequest{StudentId: studentID})

	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Contains(t, logs.String(), "GetLinkedUsers started")
	require.NotContains(t, logs.String(), "GetLinkedUser started")
}

// commandErrs — ошибки команд по таблице D2 (пункт 2): статус-код ошибки RPC.
var commandErrs = []struct {
	name     string
	reqID    string
	err      error
	wantCode codes.Code
}{
	{
		name:     "empty id",
		reqID:    "",
		err:      errors.Wrap(entities.ErrInvalidParam, "id not set"),
		wantCode: codes.InvalidArgument,
	},
	{
		name:     "not found",
		reqID:    "some-id",
		err:      errors.Wrap(entities.ErrNotFound, "not found"),
		wantCode: codes.NotFound,
	},
	{
		name:     "storage failure",
		reqID:    "some-id",
		err:      errors.Wrap(entities.ErrInternal, "storage failure"),
		wantCode: codes.Internal,
	},
}

func TestAuthService_StatusCodes(t *testing.T) {
	t.Parallel()

	rpcs := []struct {
		name   string
		expect func(factory *casetestdata.MockCommandFactory, id string, err error, ctrl *gomock.Controller)
		invoke func(svc *private.AuthService, id string) error
	}{
		{
			name: "GetLinkedUsers",
			expect: func(factory *casetestdata.MockCommandFactory, id string, err error, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand[*entities.LinkedUsers](ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(nil, err)
				factory.EXPECT().NewGetLinkedUsersCommand(id).Return(command)
			},
			invoke: func(svc *private.AuthService, id string) error {
				_, err := svc.GetLinkedUsers(context.Background(),
					&authv1.GetLinkedUsersRequest{StudentId: id})
				return err
			},
		},
		{
			name: "GetMentorGroups",
			expect: func(factory *casetestdata.MockCommandFactory, id string, err error, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand[[]*entities.Group](ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(nil, err)
				factory.EXPECT().NewGetMentorGroupsCommand(id).Return(command)
			},
			invoke: func(svc *private.AuthService, id string) error {
				_, err := svc.GetMentorGroups(context.Background(),
					&authv1.GetMentorGroupsRequest{MentorId: id})
				return err
			},
		},
		{
			name: "GetUserByID",
			expect: func(factory *casetestdata.MockCommandFactory, id string, err error, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand[*entities.User](ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(nil, err)
				factory.EXPECT().NewGetUserByIDCommand(id).Return(command)
			},
			invoke: func(svc *private.AuthService, id string) error {
				_, err := svc.GetUserByID(context.Background(),
					&authv1.GetUserByIDRequest{UserId: id})
				return err
			},
		},
		{
			name: "GetGroupTitleByID",
			expect: func(factory *casetestdata.MockCommandFactory, id string, err error, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand[string](ctrl)
				command.EXPECT().Exec(gomock.Any()).Return("", err)
				factory.EXPECT().NewGetGroupTitleByIDCommand(id).Return(command)
			},
			invoke: func(svc *private.AuthService, id string) error {
				_, err := svc.GetGroupTitleByID(context.Background(),
					&authv1.GetGroupTitleByIDRequest{GroupId: id})
				return err
			},
		},
	}

	for _, rpc := range rpcs {
		for _, tc := range commandErrs {
			name := rpc.name + ": " + tc.name
			t.Run(name, func(it *testing.T) {
				it.Parallel()

				ctrl := gomock.NewController(it)
				it.Cleanup(ctrl.Finish)

				factory := casetestdata.NewMockCommandFactory(ctrl)
				rpc.expect(factory, tc.reqID, tc.err, ctrl)

				svc, err := private.New(private.WithFactory(factory))
				require.NoError(it, err)

				err = rpc.invoke(svc, tc.reqID)
				require.Error(it, err)
				require.Equal(it, tc.wantCode, status.Code(err))
				require.NotEmpty(it, status.Convert(err).Message())
			})
		}
	}
}
