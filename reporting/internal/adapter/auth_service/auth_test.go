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
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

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

// fakeAuthServer отвечает на каждый метод фиксированным ответом или ошибкой auth.
type fakeAuthServer struct {
	authv1.UnimplementedAuthServiceServer

	linkedUsers    *authv1.LinkedUsersResponse
	linkedUsersErr error

	mentorGroups    *authv1.GroupsResponse
	mentorGroupsErr error

	user    *authv1.UserInfoResponse
	userErr error

	group    *authv1.GroupResponse
	groupErr error
}

func (s *fakeAuthServer) GetLinkedUsers(
	context.Context, *authv1.GetLinkedUsersRequest,
) (*authv1.LinkedUsersResponse, error) {
	return s.linkedUsers, s.linkedUsersErr
}

func (s *fakeAuthServer) GetMentorGroups(
	context.Context, *authv1.GetMentorGroupsRequest,
) (*authv1.GroupsResponse, error) {
	return s.mentorGroups, s.mentorGroupsErr
}

func (s *fakeAuthServer) GetUserByID(
	context.Context, *authv1.GetUserByIDRequest,
) (*authv1.UserInfoResponse, error) {
	return s.user, s.userErr
}

func (s *fakeAuthServer) GetGroupTitleByID(
	context.Context, *authv1.GetGroupTitleByIDRequest,
) (*authv1.GroupResponse, error) {
	return s.group, s.groupErr
}

// newAuthServiceUnderFake подключает адаптер к fake auth через bufconn.
func newAuthServiceUnderFake(t *testing.T, srv authv1.AuthServiceServer) *authservice.AuthService {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	authv1.RegisterAuthServiceServer(server, srv)
	go func() { _ = server.Serve(lis) }()
	t.Cleanup(server.Stop)

	// bufconn требует своего диалера; insecure-учётные данные и tracer-интерцептор
	// client.New подставляет по умолчанию. passthrough — чтобы gRPC отдал адрес
	// диалеру, а не DNS-резолверу.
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

	svc := newAuthServiceUnderFake(t, &fakeAuthServer{
		linkedUsers: &authv1.LinkedUsersResponse{
			Recipient: mentorUserInfo,
			Student:   studentUserInfo,
		},
	})

	got, err := svc.GetLinkedUsers(context.Background(), studentUserInfo.GetId())

	require.NoError(t, err)
	require.Equal(t, &entities.LinkedMentorAndStudent{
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
	}, got)
}

// 50a.5: имя span соответствует вызванному методу, не соседнему. tracer.Start
// пишет span только при активном tracer.Port; провайдер подменяется in-memory.
func TestAuthService_GetLinkedUsers_SpanName(t *testing.T) {
	// Без t.Parallel(): тест подменяет глобальный TracerProvider.
	port := tracer.NewPort("test", "test", "127.0.0.1:1", true)
	require.NoError(t, port.Start(context.Background()))
	t.Cleanup(func() { _ = port.Stop(context.Background()) })

	exporter := tracetest.NewInMemoryExporter()
	prev := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter)))

	svc := newAuthServiceUnderFake(t, &fakeAuthServer{
		linkedUsers: &authv1.LinkedUsersResponse{
			Recipient: mentorUserInfo,
			Student:   studentUserInfo,
		},
	})

	_, err := svc.GetLinkedUsers(context.Background(), studentUserInfo.GetId())
	require.NoError(t, err)

	names := make([]string, 0, len(exporter.GetSpans()))
	for _, span := range exporter.GetSpans() {
		names = append(names, span.Name)
	}
	require.Contains(t, names, "GetLinkedUsers")
	require.NotContains(t, names, "GetMentorGroups")
}

// RD «Результат сессии без получателя»: студент без ментора — статус OK
// с пустым recipient; исход не ошибка адаптера, предупреждение пишет cases.
func TestAuthService_GetLinkedUsers_StudentWithoutMentor(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	resp := &authv1.LinkedUsersResponse{
		Student: studentUserInfo,
	}
	svc := newAuthServiceUnderFake(t, &fakeAuthServer{linkedUsers: resp})

	linked, err := svc.GetLinkedUsers(context.Background(), studentUserInfo.GetId())

	require.ErrorIs(t, err, entities.ErrNotFound)
	require.Nil(t, linked)
	require.NotContains(t, logs.String(), "level=ERROR")
}

func TestAuthService_GetMentorGroups(t *testing.T) {
	t.Parallel()

	svc := newAuthServiceUnderFake(t, &fakeAuthServer{
		mentorGroups: &authv1.GroupsResponse{
			Groups: []*authv1.Group{{
				Id:   "group-id",
				Name: "Group 1",
				Students: []*authv1.Student{{
					Id:       "student-id",
					Username: "student@kvs.ru",
					Fullname: "Student",
				}},
			}},
		},
	})

	got, err := svc.GetMentorGroups(context.Background(), "mentor-id")

	require.NoError(t, err)
	require.Equal(t, []entities.Student{{
		ID:       "student-id",
		Name:     "student@kvs.ru",
		FullName: "Student",
		Group:    entities.Group{ID: "group-id", Title: "Group 1"},
	}}, got)
}

func TestAuthService_GetUserByID(t *testing.T) {
	t.Parallel()

	svc := newAuthServiceUnderFake(t, &fakeAuthServer{
		user: &authv1.UserInfoResponse{User: mentorUserInfo},
	})

	got, err := svc.GetUserByID(context.Background(), mentorUserInfo.GetId())

	require.NoError(t, err)
	require.Equal(t, &entities.User{
		ID:       "mentor-id",
		Name:     "mentor@kvs.ru",
		Fullname: "Mentor",
		Contacts: map[string]string{"email": "mentor@kvs.ru"},
		GroupID:  "mentor-group-id",
	}, got)
}

func TestAuthService_GetGroupTitleByID(t *testing.T) {
	t.Parallel()

	svc := newAuthServiceUnderFake(t, &fakeAuthServer{
		group: &authv1.GroupResponse{Group: &authv1.Group{Id: "group-id", Name: "Group 1"}},
	})

	got, err := svc.GetGroupTitleByID(context.Background(), "group-id")

	require.NoError(t, err)
	require.Equal(t, "Group 1", got)
}

// authStatuses — статус-код отказа auth → sentinel-ошибка reporting (D2, пункт 4).
var authStatuses = []struct {
	name    string
	err     error
	wantErr error
}{
	{
		name:    "empty id",
		err:     status.Error(codes.InvalidArgument, "id not set"),
		wantErr: entities.ErrInvalidParam,
	},
	{
		name:    "not found",
		err:     status.Error(codes.NotFound, "not found"),
		wantErr: entities.ErrNotFound,
	},
	{
		name:    "storage failure",
		err:     status.Error(codes.Internal, "storage failure"),
		wantErr: entities.ErrInternal,
	},
	{
		name:    "unavailable",
		err:     status.Error(codes.Unavailable, "transport failure"),
		wantErr: entities.ErrInternal,
	},
}

// RD «Ответ auth без данных не приводит к падению»: каждая строка таблицы
// проверяется на всех четырёх RPC адаптера.
func TestAuthService_StatusErrors(t *testing.T) {
	t.Parallel()

	calls := []struct {
		name   string
		fake   func(err error) *fakeAuthServer
		invoke func(svc *authservice.AuthService) error
	}{
		{
			name: "GetLinkedUsers",
			fake: func(err error) *fakeAuthServer {
				return &fakeAuthServer{linkedUsersErr: err}
			},
			invoke: func(svc *authservice.AuthService) error {
				_, err := svc.GetLinkedUsers(context.Background(), "student-id")
				return err
			},
		},
		{
			name: "GetMentorGroups",
			fake: func(err error) *fakeAuthServer {
				return &fakeAuthServer{mentorGroupsErr: err}
			},
			invoke: func(svc *authservice.AuthService) error {
				_, err := svc.GetMentorGroups(context.Background(), "mentor-id")
				return err
			},
		},
		{
			name: "GetUserByID",
			fake: func(err error) *fakeAuthServer {
				return &fakeAuthServer{userErr: err}
			},
			invoke: func(svc *authservice.AuthService) error {
				_, err := svc.GetUserByID(context.Background(), "user-id")
				return err
			},
		},
		{
			name: "GetGroupTitleByID",
			fake: func(err error) *fakeAuthServer {
				return &fakeAuthServer{groupErr: err}
			},
			invoke: func(svc *authservice.AuthService) error {
				_, err := svc.GetGroupTitleByID(context.Background(), "group-id")
				return err
			},
		},
	}

	for _, call := range calls {
		for _, tc := range authStatuses {
			name := call.name + ": " + tc.name
			t.Run(name, func(it *testing.T) {
				it.Parallel()

				svc := newAuthServiceUnderFake(it, call.fake(tc.err))

				err := call.invoke(svc)

				require.ErrorIs(it, err, tc.wantErr)
				require.ErrorContains(it, err, status.Convert(tc.err).Message())
			})
		}
	}
}

// RD «Auth недоступен»: соединение закрыто до вызова.
func TestAuthService_AuthUnavailable(t *testing.T) {
	t.Parallel()

	lis := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	authv1.RegisterAuthServiceServer(server, &fakeAuthServer{})
	go func() { _ = server.Serve(lis) }()
	t.Cleanup(server.Stop)

	svc, err := authservice.NewAuthService("passthrough:///"+lis.Addr().String(),
		authservice.WithDialOptions(
			grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
				return lis.DialContext(ctx)
			}),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		),
	)
	require.NoError(t, err)

	// Слушатель закрыт до вызова: bufconn.DialContext сразу возвращает ошибку.
	lis.Close()

	linked, err := svc.GetLinkedUsers(context.Background(), "student-id")

	require.ErrorIs(t, err, entities.ErrInternal)
	require.Nil(t, linked)
}

// RD «Ошибка адаптера хранит sentinel-ошибку и причину»: cases заворачивает
// ошибку адаптера с сохранением цепочки.
func TestAuthService_ErrorChain(t *testing.T) {
	t.Parallel()

	reason := "student with id 'student-id' not found"
	svc := newAuthServiceUnderFake(t, &fakeAuthServer{
		linkedUsersErr: status.Error(codes.NotFound, reason),
	})

	_, err := svc.GetLinkedUsers(context.Background(), "student-id")
	require.ErrorIs(t, err, entities.ErrNotFound)

	wrapped := errors.Wrap(err, "get linked users with auth client failure")

	require.ErrorIs(t, wrapped, entities.ErrNotFound)
	require.ErrorContains(t, wrapped, reason)
}
