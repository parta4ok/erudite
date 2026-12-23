package private_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/parta4ok/kvs/question/internal/entities"
	"github.com/parta4ok/kvs/question/internal/port/http/private"
	"github.com/parta4ok/kvs/question/internal/port/http/private/testdata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// QHA «Единая таблица кодов ответов»: каждая строка таблицы question даёт свой
// код и текст словаря; ошибка вне таблицы — 500 internal error.
func TestServer_GetPassedStudentsTopics_StatusMap(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "invalid param",
			err:        errors.Wrap(entities.ErrInvalidParam, "wrap context"),
			wantStatus: http.StatusBadRequest,
			wantMsg:    "invalid param",
		},
		{
			name:       "forbidden",
			err:        errors.Wrap(entities.ErrForbidden, "wrap context"),
			wantStatus: http.StatusForbidden,
			wantMsg:    "forbidden",
		},
		{
			name:       "not found",
			err:        errors.Wrap(entities.ErrNotFound, "wrap context"),
			wantStatus: http.StatusNotFound,
			wantMsg:    "not found",
		},
		{
			name:       "invalid state",
			err:        errors.Wrap(entities.ErrInvalidState, "wrap context"),
			wantStatus: http.StatusConflict,
			wantMsg:    "conflict",
		},
		{
			name:       "unprocessable entity",
			err:        errors.Wrap(entities.ErrUnprocessableEntity, "wrap context"),
			wantStatus: http.StatusUnprocessableEntity,
			wantMsg:    "unprocessable entity",
		},
		{
			name:       "outside table",
			err:        errors.New("pq: connection refused"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    "internal error",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			service := testdata.NewMockService(ctrl)
			service.EXPECT().GetPassedStudentsTopics(gomock.Any(),
				gomock.Any()).Return(nil, tc.err)

			srv, err := private.New(private.WithService(service))
			require.NoError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/kvs/v1/passed_topics",
				strings.NewReader(`{"student_ids":["id-1"]}`))
			rec := httptest.NewRecorder()

			srv.GetPassedStudentsTopics(rec, req)

			require.Equal(t, tc.wantStatus, rec.Code, "body: %s", rec.Body.String())
			require.Equal(t, "application/json", rec.Header().Get("Content-Type"))

			var envelope struct {
				StatusCode int    `json:"status_code"`
				ErrMsg     string `json:"err_msg"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
			require.Equal(t, tc.wantStatus, envelope.StatusCode)
			require.Equal(t, tc.wantMsg, envelope.ErrMsg)
			require.NotContains(t, rec.Body.String(), "pq: connection refused")
		})
	}
}

// QHA «Единообразное тело ошибки»: «Ошибка валидации в обработчике» —
// невалидный JSON даёт 400 с err_msg.
func TestServer_GetPassedStudentsTopics_InvalidJSON(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)

	srv, err := private.New(private.WithService(service))
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/kvs/v1/passed_topics",
		strings.NewReader(`{"student_ids": `))
	rec := httptest.NewRecorder()

	srv.GetPassedStudentsTopics(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code, "body: %s", rec.Body.String())

	var envelope struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
	require.Equal(t, http.StatusBadRequest, envelope.StatusCode)
	require.Equal(t, "invalid param", envelope.ErrMsg)
}

// QHA «Идентификаторы студентов в запросе пройденных тем»: тело приходит под
// ключом student_ids, сервис вызывается с этими идентификаторами.
func TestServer_GetPassedStudentsTopics_StudentIDsKey(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().GetPassedStudentsTopics(gomock.Any(),
		[]string{"id-1", "id-2"}).Return(map[string][]*entities.Topic{
		"id-1": {{ID: 1, Title: "Go"}},
	}, nil)

	srv, err := private.New(private.WithService(service))
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/kvs/v1/passed_topics",
		strings.NewReader(`{"student_ids":["id-1","id-2"]}`))
	rec := httptest.NewRecorder()

	srv.GetPassedStudentsTopics(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

	body, err := io.ReadAll(rec.Body)
	require.NoError(t, err)

	var resp struct {
		StudentsTopics map[string][]struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"students_topics"`
	}
	require.NoError(t, json.Unmarshal(body, &resp))
	require.Equal(t, "Go", resp.StudentsTopics["id-1"][0].Title)
}
