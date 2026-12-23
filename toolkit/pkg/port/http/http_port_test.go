package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/stretchr/testify/require"
)

func newTestPort(t *testing.T, routes ...Route) *Port {
	t.Helper()

	p, err := NewPort(Config{Addr: "127.0.0.1:0", Timeout: 5 * time.Second}, WithRoutes(routes...))
	require.NoError(t, err)

	return p
}

func serve(t *testing.T, p *Port, method, target string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	p.handler().ServeHTTP(rec, req)

	return rec
}

// AHA «Ответы роутера»: «Неизвестный путь» — 404 с телом единого envelope.
func TestRouter_UnknownPath(t *testing.T) {
	p := newTestPort(t, Route{
		Method:  http.MethodGet,
		Pattern: "/known",
		Handler: func(http.ResponseWriter, *http.Request) {},
	})

	rec := serve(t, p, http.MethodGet, "/auth/v1/1/mentor-groups")

	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"status_code":404,"err_msg":"not found"}`, rec.Body.String())
}

// AHA «Ответы роутера»: «Неверный метод» — 405 с телом единого envelope.
func TestRouter_MethodNotAllowed(t *testing.T) {
	p := newTestPort(t, Route{
		Method:  http.MethodPost,
		Pattern: "/auth/v1/signin",
		Handler: func(http.ResponseWriter, *http.Request) {},
	})

	rec := serve(t, p, http.MethodPatch, "/auth/v1/signin")

	require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"status_code":405,"err_msg":"method not allowed"}`, rec.Body.String())
}

// AHA «Авторизация по правам на маршрутах»: «Студент вызывает админ-эндпоинт» —
// 403, err_msg из словаря, обработчик не вызан.
func TestRequireRights_NoRight(t *testing.T) {
	p := newTestPort(t)

	called := false
	h := p.requireRights([]string{"admin"})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/auth/v1/users", nil)
	req = req.WithContext(context.WithValue(req.Context(), accessor.UserClaims,
		&accessor.Claims{Subject: "2", Rights: []string{"student"}}))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"status_code":403,"err_msg":"forbidden"}`, rec.Body.String())
	require.False(t, called)
}

// Claims нет в контексте — ошибка чтения прав: 500 internal error, обработчик не вызан.
func TestRequireRights_NoClaims(t *testing.T) {
	p := newTestPort(t)

	called := false
	h := p.requireRights([]string{"admin"})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/auth/v1/users", nil)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"status_code":500,"err_msg":"internal error"}`, rec.Body.String())
	require.False(t, called)
}

// Право есть — запрос доходит до обработчика.
func TestRequireRights_Allowed(t *testing.T) {
	p := newTestPort(t)

	called := false
	h := p.requireRights([]string{"admin"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/auth/v1/users", nil)
	req = req.WithContext(context.WithValue(req.Context(), accessor.UserClaims,
		&accessor.Claims{Subject: "1", Rights: []string{"admin"}}))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, called)
}
