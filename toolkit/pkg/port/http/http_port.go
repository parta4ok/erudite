package http

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
	toolkitport "github.com/parta4ok/kvs/toolkit/pkg/port"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

var _ toolkitport.BasePort = (*Port)(nil)

var ErrInvalidParam = errors.New("invalid param")

type Route struct {
	Method  string
	Pattern string
	Handler http.HandlerFunc
	Rights  []string
}

type Config struct {
	Addr        string
	Timeout     time.Duration
	TLSCertFile string
	TLSKeyFile  string
}

type Port struct {
	cfg         Config
	portType    string
	routes      []Route
	middlewares []func(http.Handler) http.Handler

	server   *http.Server
	accessor *accessor.RightAccessor
}

type Option func(*Port)

func WithRoutes(routes ...Route) Option {
	return func(p *Port) { p.routes = append(p.routes, routes...) }
}

func WithMiddleware(mw ...func(http.Handler) http.Handler) Option {
	return func(p *Port) { p.middlewares = append(p.middlewares, mw...) }
}

func WithType(portType string) Option {
	return func(p *Port) { p.portType = portType }
}

func NewPort(cfg Config, opts ...Option) (*Port, error) {
	if cfg.Addr == "" {
		return nil, errors.WithMessagef(ErrInvalidParam, "addr not set")
	}

	p := &Port{
		cfg:      cfg,
		portType: "http",
	}
	p.accessor = &accessor.RightAccessor{}

	for _, opt := range opts {
		opt(p)
	}

	return p, nil
}

func (p *Port) handler() http.Handler {
	router := chi.NewMux()
	router.Use(tracer.HTTPServerMiddleware)
	router.Use(p.middlewares...)
	router.Use(p.timeoutMiddleware)

	router.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteStatus(w, http.StatusNotFound)
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteStatus(w, http.StatusMethodNotAllowed)
	})

	for _, r := range p.routes {
		handler := http.Handler(r.Handler)
		if len(r.Rights) > 0 {
			handler = p.requireRights(r.Rights)(handler)
		}
		router.Method(r.Method, r.Pattern, handler)
	}

	return router
}

func (p *Port) Start(_ context.Context) error {
	p.server = &http.Server{
		Addr:              p.cfg.Addr,
		Handler:           p.handler(),
		ReadHeaderTimeout: p.cfg.Timeout,
		WriteTimeout:      p.cfg.Timeout,
		IdleTimeout:       p.cfg.Timeout,
	}

	var err error
	if p.cfg.TLSCertFile != "" {
		err = p.server.ListenAndServeTLS(p.cfg.TLSCertFile, p.cfg.TLSKeyFile)
	} else {
		err = p.server.ListenAndServe()
	}

	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return err
}

func (p *Port) Stop(ctx context.Context) error {
	if p.server == nil {
		return nil
	}
	return p.server.Shutdown(ctx)
}

func (p *Port) Type() string {
	return p.portType
}

func (p *Port) timeoutMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), p.cfg.Timeout)
		defer cancel()
		next.ServeHTTP(resp, req.WithContext(ctx))
	})
}

func (p *Port) requireRights(required []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			allowed, err := p.accessor.HasPermission(r.Context(), required)
			if err != nil {
				httpx.WriteStatus(w, http.StatusInternalServerError)
				return
			}
			if !allowed {
				httpx.WriteStatus(w, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
