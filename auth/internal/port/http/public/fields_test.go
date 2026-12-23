package public_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi"
	casetestdata "github.com/parta4ok/kvs/auth/internal/cases/testdata"
	"github.com/parta4ok/kvs/auth/internal/entities"
	entitiestestdata "github.com/parta4ok/kvs/auth/internal/entities/testdata"
	public "github.com/parta4ok/kvs/auth/internal/port/http/public"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Requests are raw JSON: the wire names are the contract under test (design D7).

func TestServer_AddUser(t *testing.T) {
	t.Parallel()

	expectedUser, err := entities.NewUser("student@kvs.ru", "password123", "Student",
		[]string{"student"}, nil, "")
	require.NoError(t, err)

	tests := []struct {
		name string
		// created non-zero: the command is expected; otherwise the request never
		// reaches the factory.
		created    bool
		rawBody    string
		wantStatus int
		wantBody   string
	}{
		{
			name:       "username field",
			created:    true,
			rawBody:    `{"username": "student@kvs.ru", "password": "password123", "fullname": "Student", "rights": ["student"]}`,
			wantStatus: http.StatusCreated,
			wantBody:   `{"user_id": "u1"}`,
		},
		{
			// The old field is ignored; the required username stays empty
			// (spec "Старые поля в запросе").
			name:       "old field only",
			rawBody:    `{"name": "student@kvs.ru"}`,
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

			if tc.created {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Message: "u1",
				}, nil)

				factory.EXPECT().NewAddUserCommand(expectedUser).Return(command)
			}

			svc, err := public.New(public.WithFactory(factory))
			require.NoError(it, err)

			router := chi.NewRouter()
			router.Put("/auth/v1/add-user", svc.AddUser)

			req, err := http.NewRequest(http.MethodPut, "/auth/v1/add-user",
				bytes.NewReader([]byte(tc.rawBody)))
			require.NoError(it, err)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			require.Equal(it, tc.wantStatus, rec.Code)
			require.Equal(it, "application/json", rec.Header().Get("Content-Type"))
			require.JSONEq(it, tc.wantBody, rec.Body.String())
		})
	}
}

func TestServer_UpdateUser(t *testing.T) {
	t.Parallel()

	newUsername := "new-name"

	tests := []struct {
		name    string
		update  *entities.UserUpdate
		rawBody string
	}{
		{
			name:    "username field",
			update:  &entities.UserUpdate{ID: "u1", Username: &newUsername},
			rawBody: `{"username": "new-name"}`,
		},
		{
			// The old field is ignored: nothing changes (spec "Старые поля в запросе").
			name:    "old field only",
			update:  &entities.UserUpdate{ID: "u1"},
			rawBody: `{"name": "x"}`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			factory := casetestdata.NewMockCommandFactory(ctrl)

			command := entitiestestdata.NewMockCommand(ctrl)
			command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
				Success: true,
				Message: "u1",
			}, nil)

			factory.EXPECT().NewUpdateUserCommand(tc.update).Return(command)

			svc, err := public.New(public.WithFactory(factory))
			require.NoError(it, err)

			router := chi.NewRouter()
			router.Patch("/auth/v1/update-user/{user_id}", svc.UpdateUser)

			req, err := http.NewRequest(http.MethodPatch, "/auth/v1/update-user/u1",
				bytes.NewReader([]byte(tc.rawBody)))
			require.NoError(it, err)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			require.Equal(it, http.StatusOK, rec.Code)
			require.Equal(it, "application/json", rec.Header().Get("Content-Type"))
			require.JSONEq(it, `{"user_id": "u1"}`, rec.Body.String())
		})
	}
}

func TestServer_GetAllUsers(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	factory := casetestdata.NewMockCommandFactory(ctrl)

	command := entitiestestdata.NewMockCommand(ctrl)
	command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
		Success: true,
		Payload: []*entities.User{{
			ID:       "u1",
			Username: "admin@kvs.ru",
			FullName: "Admin",
			Rights:   []string{"admin"},
			Contacts: map[string]string{"email": "admin@kvs.ru"},
			GroupID:  "g1",
		}},
	}, nil)

	factory.EXPECT().NewGetAllUsersCommand().Return(command)

	svc, err := public.New(public.WithFactory(factory))
	require.NoError(t, err)

	router := chi.NewRouter()
	router.Get("/auth/v1/users", svc.GetAllUsers)

	req, err := http.NewRequest(http.MethodGet, "/auth/v1/users", nil)
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `[{"id": "u1", "username": "admin@kvs.ru", "fullname": "Admin",`+
		` "rights": ["admin"], "contacts": {"email": "admin@kvs.ru"}, "group_id": "g1"}]`,
		rec.Body.String())
}

func TestServer_GetAllGroups(t *testing.T) {
	t.Parallel()

	group := entities.NewGroup("g1", "Group A")
	group.SetLinkedID("m1")
	group.AddStudents([]*entities.Student{entities.NewStudent("s1", "student@kvs.ru", "Student")})

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	factory := casetestdata.NewMockCommandFactory(ctrl)

	command := entitiestestdata.NewMockCommand(ctrl)
	command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
		Success: true,
		Payload: []*entities.Group{group},
	}, nil)

	factory.EXPECT().NewGetAllGroupsCommand().Return(command)

	svc, err := public.New(public.WithFactory(factory))
	require.NoError(t, err)

	router := chi.NewRouter()
	router.Get("/auth/v1/groups", svc.GetAllGroups)

	req, err := http.NewRequest(http.MethodGet, "/auth/v1/groups", nil)
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `[{"id": "g1", "name": "Group A", "mentor_id": "m1",`+
		` "students": [{"id": "s1", "username": "student@kvs.ru", "fullname": "Student"}]}]`,
		rec.Body.String())
}

func TestServer_AddGroup(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	factory := casetestdata.NewMockCommandFactory(ctrl)

	command := entitiestestdata.NewMockCommand(ctrl)
	command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
		Success: true,
		Message: "g1",
	}, nil)

	// mentor_id is the wire name of the linked mentor id (design D7).
	factory.EXPECT().NewAddGroupCommand("Group A", "m1").Return(command)

	svc, err := public.New(public.WithFactory(factory))
	require.NoError(t, err)

	router := chi.NewRouter()
	router.Put("/auth/v1/add-group", svc.AddGroup)

	req, err := http.NewRequest(http.MethodPut, "/auth/v1/add-group",
		bytes.NewReader([]byte(`{"title": "Group A", "mentor_id": "m1"}`)))
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"group_id": "g1"}`, rec.Body.String())
}
