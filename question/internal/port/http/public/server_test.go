package public_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi"
	"github.com/parta4ok/kvs/question/internal/entities"
	"github.com/parta4ok/kvs/question/internal/port/http/public"
	"github.com/parta4ok/kvs/question/internal/port/http/public/testdata"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const completeSessionPattern = "/kvs/v1/{session_id}/complete_session"

func completeSessionRequest(t *testing.T, body string) *http.Request {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/kvs/v1/sess-1/complete_session",
		strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), accessor.UserClaims,
		&accessor.Claims{Subject: "user-1"}))

	return req
}

// requireErrEnvelope — единое тело ошибки {"status_code", "err_msg"}
// (спека question-http-access); декодирует в контрактный httpx.ErrorResponse.
func requireErrEnvelope(t *testing.T, rec *httptest.ResponseRecorder,
	wantStatus int, wantMsg string) {
	t.Helper()

	require.Equal(t, wantStatus, rec.Code, "body: %s", rec.Body.String())
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))

	var envelope httpx.ErrorResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
	require.Equal(t, wantStatus, envelope.StatusCode)
	require.Equal(t, wantMsg, envelope.ErrMsg)
}

// QHA «Единая таблица кодов ответов»: каждая строка таблицы question даёт свой код
// и текст словаря; текст обёртки клиенту не уходит.
func TestServer_CompleteSession_StatusMap(t *testing.T) {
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
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			service := testdata.NewMockService(ctrl)
			service.EXPECT().CompleteSession(gomock.Any(), "sess-1", "user-1",
				gomock.Any()).Return(nil, tc.err)

			srv, err := public.New(public.WithService(service))
			require.NoError(t, err)

			router := chi.NewRouter()
			router.Post(completeSessionPattern, srv.CompleteSession)

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, completeSessionRequest(t,
				`{"user_answers":[{"question_id":"q-1","answers":["variant-1"]}]}`))

			requireErrEnvelope(t, rec, tc.wantStatus, tc.wantMsg)
			require.NotContains(t, rec.Body.String(), "wrap context")
		})
	}
}

// QHA «Единообразное тело ошибки»: «Хранилище недоступно» — ошибка вне таблицы
// даёт 500 с текстом словаря, текст драйвера хранилища наружу не уходит.
func TestServer_CompleteSession_StorageFailure(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().CompleteSession(gomock.Any(), "sess-1", "user-1",
		gomock.Any()).Return(nil, errors.New("pq: connection refused"))

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	router := chi.NewRouter()
	router.Post(completeSessionPattern, srv.CompleteSession)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSessionRequest(t,
		`{"user_answers":[{"question_id":"q-1","answers":["variant-1"]}]}`))

	requireErrEnvelope(t, rec, http.StatusInternalServerError, "internal error")
	require.NotContains(t, rec.Body.String(), "pq: connection refused")
}

// QHA «Единообразное тело ошибки»: «Ошибка валидации в обработчике» —
// невалидный JSON даёт 400 с err_msg.
func TestServer_StartSession_InvalidJSON(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/kvs/v1/start_session",
		strings.NewReader(`{"topics": `))
	req = req.WithContext(context.WithValue(req.Context(), accessor.UserClaims,
		&accessor.Claims{Subject: "user-1"}))

	rec := httptest.NewRecorder()
	srv.StartSession(rec, req)

	requireErrEnvelope(t, rec, http.StatusBadRequest, "invalid param")
}

// QHA «Обрабатываемая ошибка содержимого»: «Ответ без идентификатора вопроса» —
// 422, сервис не вызывается.
func TestServer_CompleteSession_AnswerWithoutQuestionID(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	// EXPECT не назначается: сервис не должен вызываться.
	service := testdata.NewMockService(ctrl)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	router := chi.NewRouter()
	router.Post(completeSessionPattern, srv.CompleteSession)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSessionRequest(t,
		`{"user_answers":[{"answers":["variant-1"]}]}`))

	requireErrEnvelope(t, rec, http.StatusUnprocessableEntity, "unprocessable entity")
}
