package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
	"github.com/pkg/errors"
)

var ErrUnauthorized = errors.New("unauthorized")

type Introspector interface {
	Introspect(ctx context.Context, token string) (*accessor.Claims, error)
}

type Option func(*config)

type config struct {
	skipPaths map[string]struct{}
}

func WithSkipPaths(paths ...string) Option {
	return func(c *config) {
		for _, path := range paths {
			c.skipPaths[path] = struct{}{}
		}
	}
}

func NewIntrospectMiddleware(introspector Introspector,
	opts ...Option,
) func(http.Handler) http.Handler {
	cfg := &config{skipPaths: make(map[string]struct{})}
	for _, opt := range opts {
		opt(cfg)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			if _, skip := cfg.skipPaths[req.URL.Path]; skip {
				next.ServeHTTP(resp, req)
				return
			}

			token, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
			if !ok || token == "" {
				httpx.WriteError(resp, http.StatusUnauthorized, "authorization header invalid")
				return
			}

			claims, err := introspector.Introspect(req.Context(), token)
			if err != nil {
				err = errors.Wrap(err, "introspection failure")
				slog.Error("introspection failure", "error", err.Error())

				if errors.Is(err, ErrUnauthorized) {
					httpx.WriteError(resp, http.StatusUnauthorized, "unauthorized")
					return
				}
				httpx.WriteError(resp, http.StatusInternalServerError, "internal error")
				return
			}

			ctx := context.WithValue(req.Context(), accessor.UserClaims, claims)
			next.ServeHTTP(resp, req.WithContext(ctx))
		})
	}
}
