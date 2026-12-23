package health

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

func okCheck(name string) Check {
	return Check{Name: name, Check: func(context.Context) error { return nil }}
}

func failingCheck(name string) Check {
	return Check{Name: name, Check: func(context.Context) error {
		return errors.New(name + " unavailable")
	}}
}

func newTestPort(t *testing.T, timeout time.Duration, checks ...Check) *Port {
	t.Helper()

	p, err := New(Config{Addr: "127.0.0.1:0", Timeout: timeout}, checks...)
	require.NoError(t, err)

	return p
}

// serve — запрос без заголовка авторизации: проверки состояния проходят без аутентификации.
func serve(t *testing.T, p *Port, method, target string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	p.handler().ServeHTTP(rec, req)

	return rec
}

// SH «Liveness»: «Процесс запущен»; SH «Readiness»: «Все проверки успешны».
func TestLiveAndReady_Ok(t *testing.T) {
	p := newTestPort(t, 5*time.Second, okCheck("postgres"))

	for _, target := range []string{"/health/live", "/health/ready"} {
		rec := serve(t, p, http.MethodGet, target)

		require.Equal(t, http.StatusOK, rec.Code, target)
		require.JSONEq(t, `{"status":"ok"}`, rec.Body.String(), target)
		require.Equal(t, "application/json", rec.Header().Get("Content-Type"), target)
	}
}

// SH «Liveness»: «Зависимость недоступна» — liveness проверки не запускает.
func TestLive_FailingCheck(t *testing.T) {
	p := newTestPort(t, 5*time.Second, failingCheck("postgres"))

	rec := serve(t, p, http.MethodGet, "/health/live")

	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"status":"ok"}`, rec.Body.String())
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
}

// SH «Readiness»: «База данных недоступна» — имя зависимости из проверки попадает в ответ.
func TestReady_Degraded(t *testing.T) {
	p := newTestPort(t, 5*time.Second,
		failingCheck("postgres"),
		okCheck("nats"),
	)

	rec := serve(t, p, http.MethodGet, "/health/ready")

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.JSONEq(t, `{"status":"degraded","dependencies":["postgres"]}`, rec.Body.String())
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
}

// SH «Readiness»: «Часть зависимостей недоступна» — имена только неудачных, в порядке объявления.
func TestReady_PartiallyDegraded(t *testing.T) {
	p := newTestPort(t, 5*time.Second,
		okCheck("postgres"),
		failingCheck("nats"),
		failingCheck("auth"),
	)

	rec := serve(t, p, http.MethodGet, "/health/ready")

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.JSONEq(t, `{"status":"degraded","dependencies":["nats","auth"]}`, rec.Body.String())
}

// SH «Readiness»: «Проверка не завершается в срок» — бюджет проверок ограничивает ответ.
func TestReady_HangingCheck(t *testing.T) {
	hanging := Check{Name: "postgres", Check: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	p := newTestPort(t, 200*time.Millisecond, hanging, okCheck("nats"))

	started := time.Now()
	rec := serve(t, p, http.MethodGet, "/health/ready")
	elapsed := time.Since(started)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.JSONEq(t, `{"status":"degraded","dependencies":["postgres"]}`, rec.Body.String())
	require.Less(t, elapsed, 200*time.Millisecond)
}

// Иной метод и иной путь: роутер порта состояния — только GET /health/live и GET /health/ready.
func TestRouting_MethodAndPath(t *testing.T) {
	p := newTestPort(t, 5*time.Second, okCheck("postgres"))

	tests := []struct {
		method     string
		target     string
		wantStatus int
	}{
		{http.MethodPost, "/health/live", http.StatusMethodNotAllowed},
		{http.MethodPost, "/health/ready", http.StatusMethodNotAllowed},
		{http.MethodGet, "/other", http.StatusNotFound},
		{http.MethodGet, "/health", http.StatusNotFound},
	}

	for _, tt := range tests {
		rec := serve(t, p, tt.method, tt.target)
		require.Equal(t, tt.wantStatus, rec.Code, tt.method+" "+tt.target)
	}
}

// Зонд живости (D8): 200 — зависимость жива; иной код и недоступный адрес — ErrDependencyUnavailable.
// Адрес — host:port, в форме конфигурации (auth_app:8060), без схемы.
func TestLiveProbe(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	degradedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer degradedSrv.Close()

	deadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	deadSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	probe := NewLiveProbe(strings.TrimPrefix(okSrv.URL, "http://"))
	require.NoError(t, probe(ctx))

	probe = NewLiveProbe(strings.TrimPrefix(degradedSrv.URL, "http://"))
	require.ErrorIs(t, probe(ctx), ErrDependencyUnavailable)

	probe = NewLiveProbe(strings.TrimPrefix(deadSrv.URL, "http://"))
	require.ErrorIs(t, probe(ctx), ErrDependencyUnavailable)
}

// Ошибки конфигурации: ошибка wiring видна в New, а не в первом ответе 503.
func TestNew_InvalidConfig(t *testing.T) {
	valid := Config{Addr: "127.0.0.1:0", Timeout: 5 * time.Second}

	tests := []struct {
		name   string
		cfg    Config
		checks []Check
	}{
		{"empty addr", Config{Timeout: 5 * time.Second}, nil},
		{"zero timeout", Config{Addr: "127.0.0.1:0"}, nil},
		{"negative timeout", Config{Addr: "127.0.0.1:0", Timeout: -time.Second}, nil},
		{"empty check name", valid, []Check{{Name: "", Check: func(context.Context) error { return nil }}}},
		{"nil check func", valid, []Check{{Name: "postgres"}}},
	}

	for _, tt := range tests {
		_, err := New(tt.cfg, tt.checks...)
		require.ErrorIs(t, err, ErrInvalidParam, tt.name)
	}
}
