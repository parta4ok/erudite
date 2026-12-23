package health

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	toolkitport "github.com/parta4ok/kvs/toolkit/pkg/port"
	"github.com/pkg/errors"
)

var _ toolkitport.BasePort = (*Port)(nil)

var (
	ErrInvalidParam          = errors.New("invalid param")
	ErrDependencyUnavailable = errors.New("dependency unavailable")
)

// Check — именованная проверка зависимости: непустая ошибка — зависимость недоступна.
type Check struct {
	Name  string
	Check func(ctx context.Context) error
}

type Config struct {
	Addr    string        // :8060
	Timeout time.Duration // 5s
}

type Port struct {
	cfg    Config
	checks []Check
	router *http.ServeMux
	server *http.Server
}

func New(cfg Config, checks ...Check) (*Port, error) {
	if cfg.Addr == "" {
		return nil, errors.WithMessage(ErrInvalidParam, "addr not set")
	}
	if cfg.Timeout <= 0 {
		return nil, errors.WithMessage(ErrInvalidParam, "timeout not set")
	}
	for _, c := range checks {
		if c.Name == "" {
			return nil, errors.WithMessage(ErrInvalidParam, "check name not set")
		}
		if c.Check == nil {
			return nil, errors.WithMessage(ErrInvalidParam, "check func not set")
		}
	}

	router := http.NewServeMux()
	p := &Port{
		cfg:    cfg,
		checks: checks,
		router: router,
		server: &http.Server{
			Addr:              cfg.Addr,
			Handler:           router,
			ReadHeaderTimeout: cfg.Timeout,
			WriteTimeout:      cfg.Timeout,
			IdleTimeout:       cfg.Timeout,
		},
	}
	router.HandleFunc("GET /health/live", p.handleLive)
	router.HandleFunc("GET /health/ready", p.handleReady)

	return p, nil
}

func (p *Port) Start(_ context.Context) error {
	err := p.server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return err
}

func (p *Port) Stop(ctx context.Context) error {
	return p.server.Shutdown(ctx)
}

func (p *Port) handler() http.Handler {
	return p.router
}

func (p *Port) handleLive(w http.ResponseWriter, _ *http.Request) {
	writeBody(w, http.StatusOK, statusBody{Status: "ok"})
}

func (p *Port) handleReady(w http.ResponseWriter, r *http.Request) {
	// Бюджет вдвое меньше WriteTimeout: ответ 503 успевает записаться и при зависшей проверке.
	ctx, cancel := context.WithTimeout(r.Context(), p.cfg.Timeout/2)
	defer cancel()

	failed := make([]string, 0, len(p.checks))
	for _, c := range p.checks {
		if err := c.Check(ctx); err != nil {
			failed = append(failed, c.Name)
		}
	}

	if len(failed) == 0 {
		writeBody(w, http.StatusOK, statusBody{Status: "ok"})
		return
	}

	writeBody(w, http.StatusServiceUnavailable, degradedBody{
		Status:       "degraded",
		Dependencies: failed,
	})
}

type statusBody struct {
	Status string `json:"status"`
}

type degradedBody struct {
	Status       string   `json:"status"`
	Dependencies []string `json:"dependencies"`
}

func writeBody(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

// NewLiveProbe — зонд живости зависимости: один GET на /health/live, успех — код 200.
func NewLiveProbe(addr string) func(ctx context.Context) error {
	addr = "http://" + addr + "/health/live"

	client := http.Client{}

	return func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
		if err != nil {
			return errors.Wrapf(ErrDependencyUnavailable, "live probe request: %v", err)
		}

		resp, err := client.Do(req)
		if err != nil {
			return errors.Wrapf(ErrDependencyUnavailable, "live probe: %v", err)
		}
		defer resp.Body.Close() //nolint:errcheck // ok

		if resp.StatusCode != http.StatusOK {
			return errors.Wrapf(ErrDependencyUnavailable, "live probe status: %d", resp.StatusCode)
		}

		return nil
	}
}
