package authservice_test

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"testing"

	authv1 "github.com/parta4ok/kvs/api/grpc/v1"
	authservice "github.com/parta4ok/kvs/reporting/internal/adapter/auth_service"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

// authErrorMessage — текст Error.message в ответе auth при отказе.
const authErrorMessage = "auth storage failure"

var (
	studentUserInfo = &authv1.UserInfo{
		Id:       "student-id",
		Username: "student@kvs.ru",
		Fullname: "Student",
		Contacts: map[string]string{"email": "student@kvs.ru"},
		GroupId:  "group-id",
	}
	mentorUserInfo = &authv1.UserInfo{
		Id:       "mentor-id",
		Username: "mentor@kvs.ru",
		Fullname: "Mentor",
		Contacts: map[string]string{"email": "mentor@kvs.ru"},
		GroupId:  "mentor-group-id",
	}
)

// fakeAuthServer отвечает на каждый метод фиксированным ответом auth.
type fakeAuthServer struct {
	authv1.UnimplementedAuthServiceServer
	linkedUsers *authv1.LinkedUsersResponse
	user        *authv1.UserInfoResponse
	group       *authv1.GroupResponse
}

func (s *fakeAuthServer) GetLinkedUsers(
	context.Context, *authv1.LinkedID,
) (*authv1.LinkedUsersResponse, error) {
	return s.linkedUsers, nil
}

func (s *fakeAuthServer) GetUserByID(
	context.Context, *authv1.UserID,
) (*authv1.UserInfoResponse, error) {
	return s.user, nil
}

func (s *fakeAuthServer) GetGroupTitleByID(
	context.Context, *authv1.GroupID,
) (*authv1.GroupResponse, error) {
	return s.group, nil
}

// newAuthServiceUnderFake подключает адаптер к fake auth через bufconn.
func newAuthServiceUnderFake(t *testing.T, srv authv1.AuthServiceServer) *authservice.AuthService {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	authv1.RegisterAuthServiceServer(server, srv)
	go func() { _ = server.Serve(lis) }()
	t.Cleanup(server.Stop)

	// При передаче любой опции client.New не подставляет значения по умолчанию:
	// учётные данные передаются вместе с диалером. passthrough — чтобы gRPC отдал
	// адрес диалеру, а не DNS-резолверу.
	svc, err := authservice.NewAuthService("passthrough:///"+lis.Addr().String(),
		authservice.WithDialOptions(
			grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
				return lis.DialContext(ctx)
			}),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		),
	)
	require.NoError(t, err)

	return svc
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

func TestAuthService_GetLinkedUsers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		resp    *authv1.LinkedUsersResponse
		want    *entities.LinkedMentorAndStudent
		wantErr error
	}{
		{
			name: "student with mentor",
			resp: &authv1.LinkedUsersResponse{
				Recipient: mentorUserInfo,
				Student:   studentUserInfo,
				Error:     &authv1.Error{},
			},
			want: &entities.LinkedMentorAndStudent{
				Mentor: &entities.User{
					ID:       "mentor-id",
					Name:     "mentor@kvs.ru",
					Fullname: "Mentor",
					Contacts: map[string]string{"email": "mentor@kvs.ru"},
					GroupID:  "mentor-group-id",
				},
				Student: &entities.User{
					ID:       "student-id",
					Name:     "student@kvs.ru",
					Fullname: "Student",
					Contacts: map[string]string{"email": "student@kvs.ru"},
					GroupID:  "group-id",
				},
			},
		},
		{
			name: "auth error",
			resp: &authv1.LinkedUsersResponse{
				Error: &authv1.Error{Message: authErrorMessage},
			},
			wantErr: entities.ErrInternal,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			svc := newAuthServiceUnderFake(it, &fakeAuthServer{linkedUsers: tc.resp})

			got, err := svc.GetLinkedUsers(context.Background(), studentUserInfo.GetId())

			if tc.wantErr != nil {
				require.ErrorIs(it, err, tc.wantErr)
				require.ErrorContains(it, err, authErrorMessage)
				require.Nil(it, got)
				return
			}

			require.NoError(it, err)
			require.Equal(it, tc.want, got)
		})
	}
}

// Ответ auth по D1: студент без ментора — пустой Recipient при пустом Error.
func TestAuthService_GetLinkedUsers_StudentWithoutMentor(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	resp := &authv1.LinkedUsersResponse{
		Student: studentUserInfo,
		Error:   &authv1.Error{},
	}
	svc := newAuthServiceUnderFake(t, &fakeAuthServer{linkedUsers: resp})

	linked, err := svc.GetLinkedUsers(context.Background(), studentUserInfo.GetId())

	require.ErrorIs(t, err, entities.ErrNotFound)
	require.Nil(t, linked)
	require.NotContains(t, logs.String(), "level=ERROR")
}

func TestAuthService_GetUserByID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		resp    *authv1.UserInfoResponse
		want    *entities.User
		wantErr error
	}{
		{
			name: "user found",
			resp: &authv1.UserInfoResponse{User: mentorUserInfo},
			want: &entities.User{
				ID:       "mentor-id",
				Name:     "mentor@kvs.ru",
				Fullname: "Mentor",
				Contacts: map[string]string{"email": "mentor@kvs.ru"},
				GroupID:  "mentor-group-id",
			},
		},
		{
			name:    "auth error",
			resp:    &authv1.UserInfoResponse{Error: &authv1.Error{Message: authErrorMessage}},
			wantErr: entities.ErrInternal,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			svc := newAuthServiceUnderFake(it, &fakeAuthServer{user: tc.resp})

			got, err := svc.GetUserByID(context.Background(), mentorUserInfo.GetId())

			if tc.wantErr != nil {
				require.ErrorIs(it, err, tc.wantErr)
				require.ErrorContains(it, err, authErrorMessage)
				require.Nil(it, got)
				return
			}

			require.NoError(it, err)
			require.Equal(it, tc.want, got)
		})
	}
}

func TestAuthService_GetGroupTitleByID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		resp    *authv1.GroupResponse
		want    string
		wantErr error
	}{
		{
			name: "group found",
			resp: &authv1.GroupResponse{Group: &authv1.Group{Id: "group-id", Name: "Group 1"}},
			want: "Group 1",
		},
		{
			name:    "auth error",
			resp:    &authv1.GroupResponse{Error: &authv1.Error{Message: authErrorMessage}},
			wantErr: entities.ErrInternal,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			svc := newAuthServiceUnderFake(it, &fakeAuthServer{group: tc.resp})

			got, err := svc.GetGroupTitleByID(context.Background(), "group-id")

			if tc.wantErr != nil {
				require.ErrorIs(it, err, tc.wantErr)
				require.ErrorContains(it, err, authErrorMessage)
				require.Empty(it, got)
				return
			}

			require.NoError(it, err)
			require.Equal(it, tc.want, got)
		})
	}
}
