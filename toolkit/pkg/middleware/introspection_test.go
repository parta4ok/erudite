package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
	"github.com/stretchr/testify/require"
)

type fakeIntrospector struct {
	claims *accessor.Claims
	err    error
}

func (f *fakeIntrospector) Introspect(_ context.Context, _ string) (*accessor.Claims, error) {
	return f.claims, f.err
}

func TestNewIntrospectMiddleware(t *testing.T) {
	t.Parallel()

	claims := &accessor.Claims{Subject: "1", Username: "user", Rights: []string{"admin"}}

	tests := []struct {
		name         string
		skipPaths    []string
		target       string
		authHeader   string
		introspector Introspector
		wantStatus   int
		wantNext     bool
		wantClaims   *accessor.Claims
		wantErrMsg   string
	}{
		{
			name:         "skip path passes without token",
			skipPaths:    []string{"/public"},
			target:       "/public",
			introspector: &fakeIntrospector{err: errors.New("must not be called")},
			wantStatus:   http.StatusOK,
			wantNext:     true,
		},
		{
			name:         "missing header",
			target:       "/private",
			introspector: &fakeIntrospector{},
			wantStatus:   http.StatusUnauthorized,
			wantErrMsg:   "authorization header invalid",
		},
		{
			name:         "invalid header prefix",
			target:       "/private",
			authHeader:   "Basic abc",
			introspector: &fakeIntrospector{},
			wantStatus:   http.StatusUnauthorized,
			wantErrMsg:   "authorization header invalid",
		},
		{
			name:         "introspector unauthorized",
			target:       "/private",
			authHeader:   "Bearer token",
			introspector: &fakeIntrospector{err: ErrUnauthorized},
			wantStatus:   http.StatusUnauthorized,
			wantErrMsg:   "unauthorized",
		},
		{
			name:         "introspector internal error",
			target:       "/private",
			authHeader:   "Bearer token",
			introspector: &fakeIntrospector{err: errors.New("db down")},
			wantStatus:   http.StatusInternalServerError,
			wantErrMsg:   "internal error",
		},
		{
			name:         "success puts claims into context",
			target:       "/private",
			authHeader:   "Bearer token",
			introspector: &fakeIntrospector{claims: claims},
			wantStatus:   http.StatusOK,
			wantNext:     true,
			wantClaims:   claims,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			var (
				nextCalled bool
				gotClaims  *accessor.Claims
			)
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				if v, ok := r.Context().Value(accessor.UserClaims).(*accessor.Claims); ok {
					gotClaims = v
				}
				w.WriteHeader(http.StatusOK)
			})

			opts := make([]Option, 0, 1)
			if len(tc.skipPaths) > 0 {
				opts = append(opts, WithSkipPaths(tc.skipPaths...))
			}
			handler := NewIntrospectMiddleware(tc.introspector, opts...)(next)

			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			require.Equal(it, tc.wantStatus, rec.Code)
			require.Equal(it, tc.wantNext, nextCalled)
			require.Equal(it, tc.wantClaims, gotClaims)

			if tc.wantStatus != http.StatusOK {
				require.Equal(it, "application/json", rec.Header().Get("Content-Type"))
				var body httpx.ErrorResponse
				require.NoError(it, json.Unmarshal(rec.Body.Bytes(), &body))
				require.Equal(it, tc.wantStatus, body.StatusCode)
				require.Equal(it, tc.wantErrMsg, body.ErrMsg)
			}
		})
	}
}
