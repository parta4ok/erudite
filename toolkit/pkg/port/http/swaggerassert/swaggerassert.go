// Package swaggerassert is the shared helper of the contract tests
// "committed swagger spec = Routes()" for the auth, question and reporting
// ports (design decision D8, item 6): one copy in toolkit instead of a copy
// per service.
package swaggerassert

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	httpport "github.com/parta4ok/kvs/toolkit/pkg/port/http"
	"github.com/stretchr/testify/require"
)

// AssertSpecMatchesServedRoutes checks that the committed swagger spec
// (specFile, path relative to the repository root) declares exactly the
// routes that the port code serves (method + path, relative to the spec
// basePath). The specs under api/http/v1 are contract documents: they must
// track the code, otherwise the published contract drifts
// (study_platform-2hw: the specs of the public and private ports were crossed).
func AssertSpecMatchesServedRoutes(
	t *testing.T,
	specFile, portName, regenTask string,
	portRoutes []httpport.Route,
) {
	t.Helper()

	basePath, committed := SpecRoutes(t, filepath.Join(RepoRoot(t), specFile))
	served := servedRoutes(t, basePath, portRoutes)

	require.Equal(t, served, committed,
		"committed swagger spec %s does not match the routes served by the %s port code; "+
			"regenerate the spec with `task %s` and commit it (study_platform-2hw)",
		specFile, portName, regenTask)
}

func servedRoutes(t *testing.T, basePath string, portRoutes []httpport.Route) []string {
	t.Helper()

	routes := make([]string, 0, len(portRoutes))
	for _, r := range portRoutes {
		routes = append(routes,
			strings.ToUpper(r.Method)+" "+strings.TrimPrefix(r.Pattern, basePath))
	}
	slices.Sort(routes)

	return routes
}

// SpecRoutes parses the swagger spec file and returns its basePath and the
// sorted list of "METHOD /path" routes the spec declares.
func SpecRoutes(t *testing.T, specFile string) (basePath string, routes []string) {
	t.Helper()

	// #nosec G304 -- test-support code: the path comes from in-repo test callers.
	raw, err := os.ReadFile(specFile)
	require.NoError(t, err)

	var spec struct {
		BasePath string         `json:"basePath"`
		Paths    map[string]any `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(raw, &spec))

	for path, ops := range spec.Paths {
		operations, ok := ops.(map[string]any)
		if !ok {
			continue
		}
		for method := range operations {
			if isHTTPMethod(method) {
				routes = append(routes, strings.ToUpper(method)+" "+path)
			}
		}
	}
	slices.Sort(routes)

	return spec.BasePath, routes
}

func isHTTPMethod(s string) bool {
	return slices.Contains(
		[]string{"get", "post", "put", "delete", "patch", "head", "options", "trace"},
		s)
}

// RepoRoot resolves the repository root from this file's location
// (<root>/toolkit/pkg/port/http/swaggerassert).
func RepoRoot(t *testing.T) string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "runtime.Caller failed")

	root := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(
		filepath.Dir(thisFile))))))
	require.FileExists(t, filepath.Join(root, "taskfile.yml"),
		"repo root resolved from %s looks wrong", thisFile)

	return root
}
