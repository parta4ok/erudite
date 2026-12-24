package public_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi"
	casetestdata "github.com/parta4ok/kvs/auth/internal/cases/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	entitiestestdata "github.com/parta4ok/kvs/auth/internal/entities/testdata"
	public "github.com/parta4ok/kvs/auth/internal/port/http/public"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// errBodyWriter fails every Write like a dropped connection and counts header
// and body writes, proving the handler sends the status line exactly once and
// never appends an error body after it.
type errBodyWriter struct {
	header         http.Header
	status         int
	writeHeaderCnt int
	writeCnt       int
}

func newErrBodyWriter() *errBodyWriter {
	return &errBodyWriter{header: make(http.Header)}
}

func (w *errBodyWriter) Header() http.Header { return w.header }

func (w *errBodyWriter) WriteHeader(status int) {
	w.writeHeaderCnt++
	if w.status == 0 {
		w.status = status
	}
}

func (w *errBodyWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	w.writeCnt++

	return 0, errors.New("connection reset by peer")
}

func TestServer_BodyWriteFailure_NoSecondHeader(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		claims     *accessor.Claims
		setup      func(factory *casetestdata.MockCommandFactory, ctrl *gomock.Controller)
		wantStatus int
	}{
		{
			name:   "signin",
			method: http.MethodPost,
			path:   "/auth/v1/signin",
			body:   `{"username": "admin@kvs.ru", "password": "password123"}`,
			setup: func(factory *casetestdata.MockCommandFactory, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Message: "jwt-token",
				}, nil)
				factory.EXPECT().NewSignInCommand("admin@kvs.ru", "password123").Return(command)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:   "add user",
			method: http.MethodPut,
			path:   "/auth/v1/add-user",
			body:   `{"username": "u1", "password": "p", "fullname": "F", "rights": ["read"]}`,
			setup: func(factory *casetestdata.MockCommandFactory, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Message: "user-id",
				}, nil)
				factory.EXPECT().NewAddUserCommand(gomock.Any()).Return(command)
			},
			wantStatus: http.StatusCreated,
		},
		{
			name:   "update user",
			method: http.MethodPatch,
			path:   "/auth/v1/update-user/user-1",
			body:   `{}`,
			setup: func(factory *casetestdata.MockCommandFactory, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Message: "user-1",
				}, nil)
				factory.EXPECT().NewUpdateUserCommand(gomock.Any()).Return(command)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:   "add group",
			method: http.MethodPut,
			path:   "/auth/v1/add-group",
			body:   `{"title": "T", "mentor_id": "m1"}`,
			setup: func(factory *casetestdata.MockCommandFactory, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Message: "group-id",
				}, nil)
				factory.EXPECT().NewAddGroupCommand("T", "m1").Return(command)
			},
			wantStatus: http.StatusCreated,
		},
		{
			name:   "mentor groups",
			method: http.MethodGet,
			path:   "/auth/v1/mentor-groups",
			claims: &accessor.Claims{Subject: "mentor-id"},
			setup: func(factory *casetestdata.MockCommandFactory, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Payload: []*entities.Group{},
				}, nil)
				factory.EXPECT().NewGetMentorGroupsCommand("mentor-id").Return(command)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:   "all users",
			method: http.MethodGet,
			path:   "/auth/v1/users",
			setup: func(factory *casetestdata.MockCommandFactory, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Payload: []*entities.User{},
				}, nil)
				factory.EXPECT().NewGetAllUsersCommand().Return(command)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:   "all groups",
			method: http.MethodGet,
			path:   "/auth/v1/groups",
			setup: func(factory *casetestdata.MockCommandFactory, ctrl *gomock.Controller) {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Payload: []*entities.Group{},
				}, nil)
				factory.EXPECT().NewGetAllGroupsCommand().Return(command)
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			factory := casetestdata.NewMockCommandFactory(ctrl)
			tc.setup(factory, ctrl)

			svc, err := public.New(public.WithFactory(factory))
			require.NoError(it, err)

			router := chi.NewRouter()
			router.Post("/auth/v1/signin", svc.Signin)
			router.Put("/auth/v1/add-user", svc.AddUser)
			router.Put("/auth/v1/add-group", svc.AddGroup)
			router.Patch("/auth/v1/update-user/{user_id}", svc.UpdateUser)
			router.Get("/auth/v1/mentor-groups", svc.GetMentorGroups)
			router.Get("/auth/v1/users", svc.GetAllUsers)
			router.Get("/auth/v1/groups", svc.GetAllGroups)

			// io.Reader keeps body a true nil for bodyless requests: a typed nil
			// *strings.Reader panics inside http.NewRequest.
			var body io.Reader
			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}

			req, err := http.NewRequest(tc.method, tc.path, body)
			require.NoError(it, err)
			if tc.claims != nil {
				req = req.WithContext(context.WithValue(req.Context(), accessor.UserClaims, tc.claims))
			}

			resp := newErrBodyWriter()
			router.ServeHTTP(resp, req)

			require.Equal(it, 1, resp.writeHeaderCnt, "status line must be written exactly once")
			require.Equal(it, tc.wantStatus, resp.status)
			require.Equal(it, 1, resp.writeCnt,
				"only the success body; an error body must not follow the already sent status")
		})
	}
}
