package public_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi"
	casetestdata "github.com/parta4ok/kvs/auth/internal/cases/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	entitiestestdata "github.com/parta4ok/kvs/auth/internal/entities/testdata"
	public "github.com/parta4ok/kvs/auth/internal/port/http/public"
	"github.com/parta4ok/kvs/auth/pkg/dto"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
	httpport "github.com/parta4ok/kvs/toolkit/pkg/port/http"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestServer_GetMentorGroups(t *testing.T) {
	t.Parallel()

	const mentorID = "mentor-id"

	group := entities.NewGroup("group-id", "Group")
	group.AddStudents([]*entities.Student{entities.NewStudent("student-id", "student@kvs.ru", "Student")})

	tests := []struct {
		name string
		// claims nil: no claims in the request context.
		claims *accessor.Claims
		// groups nil: the command must not be created — the factory mock gets no expectations.
		groups     []*entities.Group
		wantStatus int
		wantBody   string
	}{
		{
			name:       "no claims",
			wantStatus: http.StatusForbidden,
			wantBody:   `{"status_code": 403, "err_msg": "forbidden"}`,
		},
		{
			name:       "mentor without groups",
			claims:     &accessor.Claims{Subject: mentorID},
			groups:     []*entities.Group{},
			wantStatus: http.StatusOK,
			wantBody:   `[]`,
		},
		{
			name:       "mentor requests own groups",
			claims:     &accessor.Claims{Subject: mentorID},
			groups:     []*entities.Group{group},
			wantStatus: http.StatusOK,
			wantBody: `[{"id": "group-id", "name": "Group",` +
				` "students": [{"id": "student-id", "username": "student@kvs.ru", "fullname": "Student"}]}]`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			factory := casetestdata.NewMockCommandFactory(ctrl)

			if tc.groups != nil {
				command := entitiestestdata.NewMockCommand[[]*entities.Group](ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(tc.groups, nil)

				// The mentor is the token subject, not a path parameter.
				factory.EXPECT().NewGetMentorGroupsCommand(mentorID).Return(command)
			}

			svc, err := public.New(public.WithFactory(factory))
			require.NoError(it, err)

			router := chi.NewRouter()
			router.Get("/auth/v1/mentor-groups", svc.GetMentorGroups)

			req, err := http.NewRequest(http.MethodGet, "/auth/v1/mentor-groups", nil)
			require.NoError(it, err)
			if tc.claims != nil {
				req = req.WithContext(context.WithValue(req.Context(), accessor.UserClaims, tc.claims))
			}

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			require.Equal(it, tc.wantStatus, rec.Code)
			require.Equal(it, "application/json", rec.Header().Get("Content-Type"))
			require.JSONEq(it, tc.wantBody, rec.Body.String())
		})
	}
}

func TestServer_Routes_MentorGroups(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	svc, err := public.New(public.WithFactory(casetestdata.NewMockCommandFactory(ctrl)))
	require.NoError(t, err)

	var mentorGroupRoutes []httpport.Route
	for _, route := range svc.Routes() {
		if strings.Contains(route.Pattern, "mentor-groups") {
			mentorGroupRoutes = append(mentorGroupRoutes, route)
		}
	}

	require.Len(t, mentorGroupRoutes, 1)
	require.Equal(t, http.MethodGet, mentorGroupRoutes[0].Method)
	// The mentor is the token subject: the pattern carries no {user_id}.
	require.Equal(t, "/auth/v1/mentor-groups", mentorGroupRoutes[0].Pattern)
	require.Equal(t, []string{accessor.RoleMentor}, mentorGroupRoutes[0].Rights)
}

func TestServer_Signin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// rawBody non-empty: sent as-is (broken JSON or an explicit wire-name check);
		// otherwise marshaled from username and password.
		rawBody    string
		username   string
		password   string
		execResult string
		execErr    error
		wantStatus int
		wantBody   string
	}{
		{
			name:       "signin without token",
			username:   "admin@kvs.ru",
			password:   "password123",
			execResult: "jwt-token",
			wantStatus: http.StatusOK,
			wantBody:   `{"token": "jwt-token"}`,
		},
		{
			name:       "signin with username field",
			rawBody:    `{"username": "admin@kvs.ru", "password": "password123"}`,
			username:   "admin@kvs.ru",
			password:   "password123",
			execResult: "jwt-token",
			wantStatus: http.StatusOK,
			wantBody:   `{"token": "jwt-token"}`,
		},
		{
			// The old field is ignored; the required username stays empty
			// (spec "Старые поля в запросе").
			name:       "signin with old field only",
			rawBody:    `{"login": "admin@kvs.ru"}`,
			execErr:    errors.Wrap(entities.ErrInvalidParam, "username is required"),
			wantStatus: http.StatusBadRequest,
			wantBody:   `{"status_code": 400, "err_msg": "invalid param"}`,
		},
		{
			name:       "unknown user",
			username:   "unknown@kvs.ru",
			password:   "password123",
			execErr:    errors.Wrap(entities.ErrInvalidPassword, "GetUserByUsername: unknown user"),
			wantStatus: http.StatusUnauthorized,
			wantBody:   `{"status_code": 401, "err_msg": "unauthorized"}`,
		},
		{
			name:       "wrong password",
			username:   "admin@kvs.ru",
			password:   "wrong-password",
			execErr:    errors.Wrapf(entities.ErrInvalidPassword, "approvePassword failure: hash mismatch"),
			wantStatus: http.StatusUnauthorized,
			wantBody:   `{"status_code": 401, "err_msg": "unauthorized"}`,
		},
		{
			name:       "storage failure",
			username:   "admin@kvs.ru",
			password:   "password123",
			execErr:    errors.New("db is down"),
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"status_code": 500, "err_msg": "internal error"}`,
		},
		{
			name:       "invalid json body",
			rawBody:    `{`,
			wantStatus: http.StatusBadRequest,
			wantBody:   `{"status_code": 400, "err_msg": "invalid param"}`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			factory := casetestdata.NewMockCommandFactory(ctrl)

			if tc.execResult != "" || tc.execErr != nil {
				command := entitiestestdata.NewMockCommand[string](ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(tc.execResult, tc.execErr)

				factory.EXPECT().NewSignInCommand(tc.username, tc.password).Return(command)
			}

			svc, err := public.New(public.WithFactory(factory))
			require.NoError(it, err)

			router := chi.NewRouter()
			router.Post("/auth/v1/signin", svc.Signin)

			body := tc.rawBody
			if body == "" {
				data, err := json.Marshal(&dto.SigninRequestDTO{Username: tc.username, Password: tc.password})
				require.NoError(it, err)
				body = string(data)
			}

			// No Authorization header: signin is a public route.
			req, err := http.NewRequest(http.MethodPost, "/auth/v1/signin", bytes.NewReader([]byte(body)))
			require.NoError(it, err)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			require.Equal(it, tc.wantStatus, rec.Code)
			require.Equal(it, "application/json", rec.Header().Get("Content-Type"))
			require.JSONEq(it, tc.wantBody, rec.Body.String())
		})
	}
}

func TestServer_Signin_TableRows(t *testing.T) {
	t.Parallel()

	// Every row of the auth table on a pkg/errors-wrapped error: the wrap text
	// must not reach the client.
	tests := []struct {
		name       string
		execErr    error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "ErrInvalidParam",
			execErr:    errors.Wrap(entities.ErrInvalidParam, "handler wrap"),
			wantStatus: http.StatusBadRequest,
			wantMsg:    "invalid param",
		},
		{
			name:       "ErrInvalidPassword",
			execErr:    errors.Wrap(entities.ErrInvalidPassword, "handler wrap"),
			wantStatus: http.StatusUnauthorized,
			wantMsg:    "unauthorized",
		},
		{
			name:       "ErrForbidden",
			execErr:    errors.Wrap(entities.ErrForbidden, "handler wrap"),
			wantStatus: http.StatusForbidden,
			wantMsg:    "forbidden",
		},
		{
			name:       "ErrNotFound",
			execErr:    errors.Wrap(entities.ErrNotFound, "handler wrap"),
			wantStatus: http.StatusNotFound,
			wantMsg:    "not found",
		},
		{
			name:       "ErrAlreadyExists",
			execErr:    errors.Wrap(entities.ErrAlreadyExists, "handler wrap"),
			wantStatus: http.StatusConflict,
			wantMsg:    "conflict",
		},
		{
			name:       "ErrUnprocessableEntity",
			execErr:    errors.Wrap(entities.ErrUnprocessableEntity, "handler wrap"),
			wantStatus: http.StatusUnprocessableEntity,
			wantMsg:    "unprocessable entity",
		},
		{
			name:       "ErrInvalidState",
			execErr:    errors.Wrap(entities.ErrInvalidState, "handler wrap"),
			wantStatus: http.StatusConflict,
			wantMsg:    "conflict",
		},
		{
			name:       "error outside the table",
			execErr:    errors.New("unexpected failure"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    "internal error",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			factory := casetestdata.NewMockCommandFactory(ctrl)

			command := entitiestestdata.NewMockCommand[string](ctrl)
			command.EXPECT().Exec(gomock.Any()).Return("", tc.execErr)
			factory.EXPECT().NewSignInCommand("admin@kvs.ru", "password123").Return(command)

			svc, err := public.New(public.WithFactory(factory))
			require.NoError(it, err)

			router := chi.NewRouter()
			router.Post("/auth/v1/signin", svc.Signin)

			data, err := json.Marshal(&dto.SigninRequestDTO{Username: "admin@kvs.ru", Password: "password123"})
			require.NoError(it, err)

			req, err := http.NewRequest(http.MethodPost, "/auth/v1/signin", bytes.NewReader(data))
			require.NoError(it, err)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			require.Equal(it, tc.wantStatus, rec.Code)
			require.Equal(it, "application/json", rec.Header().Get("Content-Type"))

			var errResp httpx.ErrorResponse
			require.NoError(it, json.Unmarshal(rec.Body.Bytes(), &errResp))
			require.Equal(it, tc.wantStatus, errResp.StatusCode)
			require.Equal(it, tc.wantMsg, errResp.ErrMsg)
		})
	}
}
