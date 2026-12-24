package public_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/parta4ok/kvs/reporting/internal/port/http/public"
	"github.com/parta4ok/kvs/reporting/internal/port/testdata"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func passedTopicsRequestWithClaims(t *testing.T, claims *accessor.Claims) *http.Request {
	t.Helper()

	req := httptest.NewRequest(http.MethodGet, "/reporting/v1/passed-topics", nil)

	return req.WithContext(context.WithValue(req.Context(), accessor.UserClaims, claims))
}

func passedTopicsRequest(t *testing.T, subject string) *http.Request {
	t.Helper()

	if subject == "" {
		return httptest.NewRequest(http.MethodGet, "/reporting/v1/passed-topics", nil)
	}

	return passedTopicsRequestWithClaims(t, &accessor.Claims{Subject: subject})
}

// requireErrEnvelope — единое тело ошибки {"status_code", "err_msg"}
// (спека reporting-http-access); декодирует в контрактный httpx.ErrorResponse.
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

// RHA «Отчёты ментора по субъекту токена»: «Ментор получает свои отчёты» —
// задача ставится в очередь по субъекту токена, ответ 202 с пустым телом.
func TestServer_GetPassedTopics_Accepted(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().GetPassedTopicsByGroups(gomock.Any(), "user-1").Return(nil)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	srv.GetPassedTopics(rec, passedTopicsRequest(t, "user-1"))

	require.Equal(t, http.StatusAccepted, rec.Code)
	require.Empty(t, rec.Body.String())
}

// RHA «Единообразное тело ошибки»: каждая строка таблицы reporting даёт свой код
// и текст словаря; текст обёртки клиенту не уходит.
func TestServer_GetPassedTopics_StatusMap(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "forbidden",
			err:        errors.Wrap(entities.ErrForbidden, "wrap context"),
			wantStatus: http.StatusForbidden,
			wantMsg:    "forbidden",
		},
		{
			name:       "service unavailable",
			err:        errors.Wrap(entities.ErrServiceUnavailable, "wrap context"),
			wantStatus: http.StatusServiceUnavailable,
			wantMsg:    "service unavailable",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			service := testdata.NewMockService(ctrl)
			service.EXPECT().GetPassedTopicsByGroups(gomock.Any(), "user-1").Return(tc.err)

			srv, err := public.New(public.WithService(service))
			require.NoError(t, err)

			rec := httptest.NewRecorder()
			srv.GetPassedTopics(rec, passedTopicsRequest(t, "user-1"))

			requireErrEnvelope(t, rec, tc.wantStatus, tc.wantMsg)
			require.NotContains(t, rec.Body.String(), "wrap context")
		})
	}
}

// RHA «Единообразное тело ошибки»: ошибка вне таблицы (остановленный сервис) —
// 500 с текстом словаря, внутренний контекст наружу не уходит.
func TestServer_GetPassedTopics_UnknownError(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().GetPassedTopicsByGroups(gomock.Any(), "user-1").
		Return(errors.Wrap(entities.ErrReportingServiceStopped, "wrap context"))

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	srv.GetPassedTopics(rec, passedTopicsRequest(t, "user-1"))

	requireErrEnvelope(t, rec, http.StatusInternalServerError, "internal error")
	require.NotContains(t, rec.Body.String(), "wrap context")
}

// D1 enforce-ownership: отсутствие субъекта — конфигурационная ошибка
// (middleware не отработал) — ErrInternal → 500, сервис не вызывается.
func TestServer_GetPassedTopics_SubjectMissing(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	// EXPECT не назначается: сервис не должен вызываться.
	service := testdata.NewMockService(ctrl)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	srv.GetPassedTopics(rec, passedTopicsRequest(t, ""))

	requireErrEnvelope(t, rec, http.StatusInternalServerError, "internal error")
}

// Пустой субъект в claims: accessor.Subject даёт ok=false — тот же исход
// 500, мёртвая половина условия mentorID == "" убрана.
func TestServer_GetPassedTopics_EmptySubject(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	// EXPECT не назначается: сервис не должен вызываться.
	service := testdata.NewMockService(ctrl)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	srv.GetPassedTopics(rec, passedTopicsRequestWithClaims(t, &accessor.Claims{Subject: ""}))

	requireErrEnvelope(t, rec, http.StatusInternalServerError, "internal error")
}
