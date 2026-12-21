package public_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi"
	"github.com/golang/mock/gomock"
	"github.com/parta4ok/kvs/auth/internal/entities"
	entitiestestdata "github.com/parta4ok/kvs/auth/internal/entities/testdata"
	public "github.com/parta4ok/kvs/auth/internal/port/http/public"
	porttestdata "github.com/parta4ok/kvs/auth/internal/port/testdata"
	"github.com/parta4ok/kvs/auth/pkg/dto"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/stretchr/testify/require"
)

func TestServer_GetMentorGroups(t *testing.T) {
	t.Parallel()

	const mentorID = "mentor-id"

	group := entities.NewGroup("group-id", "Group")
	group.AddStudents([]*entities.Student{entities.NewStudent("student-id", "student@kvs.ru", "Student")})

	tests := []struct {
		name string
		// userID is the {user_id} path parameter.
		userID string
		// claims nil: no claims in the request context.
		claims *accessor.Claims
		// groups nil: the command must not be created — the factory mock gets no expectations.
		groups     []*entities.Group
		wantStatus int
	}{
		{
			name:       "another mentor's id",
			userID:     "another-mentor-id",
			claims:     &accessor.Claims{Subject: mentorID},
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "no claims",
			userID:     mentorID,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "own id",
			userID:     mentorID,
			claims:     &accessor.Claims{Subject: mentorID},
			groups:     []*entities.Group{group},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			factory := porttestdata.NewMockCommandFactory(ctrl)

			if tc.groups != nil {
				command := entitiestestdata.NewMockCommand(ctrl)
				command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
					Success: true,
					Payload: tc.groups,
				}, nil)

				factory.EXPECT().NewGetMentorGroupsCommand(tc.userID).Return(command)
			}

			svc, err := public.New(public.WithFactory(factory))
			require.NoError(it, err)

			router := chi.NewRouter()
			router.Get("/auth/v1/{user_id}/mentor-groups", svc.GetMentorGroups)

			req, err := http.NewRequest(http.MethodGet, "/auth/v1/"+tc.userID+"/mentor-groups", nil)
			require.NoError(it, err)
			if tc.claims != nil {
				req = req.WithContext(context.WithValue(req.Context(), accessor.UserClaims, tc.claims))
			}

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			require.Equal(it, tc.wantStatus, rec.Code)

			if tc.wantStatus == http.StatusForbidden {
				var errDTO dto.ErrorDTO
				require.NoError(it, json.Unmarshal(rec.Body.Bytes(), &errDTO))
				require.Equal(it, http.StatusForbidden, errDTO.StatusCode)

				return
			}

			var groups []dto.GroupDTO
			require.NoError(it, json.Unmarshal(rec.Body.Bytes(), &groups))
			require.Equal(it, []dto.GroupDTO{{
				ID:       "group-id",
				Name:     "Group",
				Students: []dto.StudentDTO{{ID: "student-id", Name: "student@kvs.ru", Fullname: "Student"}},
			}}, groups)
		})
	}
}
