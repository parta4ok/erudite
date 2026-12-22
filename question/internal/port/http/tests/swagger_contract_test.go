package tests_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/parta4ok/kvs/question/internal/port/http/private"
	privateTestdata "github.com/parta4ok/kvs/question/internal/port/http/private/testdata"
	"github.com/parta4ok/kvs/question/internal/port/http/public"
	publicTestdata "github.com/parta4ok/kvs/question/internal/port/http/public/testdata"
	httpport "github.com/parta4ok/kvs/toolkit/pkg/port/http"
	"github.com/stretchr/testify/require"
)

const (
	publicSpecRepoRel  = "api/http/v1/question/public/swagger.json"
	privateSpecRepoRel = "api/http/v1/question/private/swagger.json"

	publicRegenTask  = "swag_gen_question_public"
	privateRegenTask = "swag_gen_question_private"
)

func TestPublicSwaggerSpecMatchesServedRoutes(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	srv, err := public.New(public.WithService(publicTestdata.NewMockService(ctrl)))
	require.NoError(t, err)

	assertSpecMatchesServedRoutes(t,
		filepath.Join(repoRoot(t), publicSpecRepoRel),
		"public", publicRegenTask, srv.Routes())
}

func TestPrivateSwaggerSpecMatchesServedRoutes(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	srv, err := private.New(private.WithService(privateTestdata.NewMockService(ctrl)))
	require.NoError(t, err)

	assertSpecMatchesServedRoutes(t,
		filepath.Join(repoRoot(t), privateSpecRepoRel),
		"private", privateRegenTask, srv.Routes())
}

// assertSpecMatchesServedRoutes checks that the committed swagger spec declares
// exactly the routes that the port code serves (method + path, relative to the
// spec basePath). The specs under api/http/v1/question are contract documents:
// they must track the code, otherwise the published contract drifts
// (study_platform-2hw: the specs of the public and private ports were crossed).
func assertSpecMatchesServedRoutes(
	t *testing.T,
	specFile, portName, regenTask string,
	portRoutes []httpport.Route,
) {
	t.Helper()

	basePath, committed := specRoutes(t, specFile)
	served := servedRoutes(t, basePath, portRoutes)

	require.Equal(t, served, committed,
		"committed swagger spec %s does not match the routes served by the question %s port code; "+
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

func specRoutes(t *testing.T, specFile string) (basePath string, routes []string) {
	t.Helper()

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

func repoRoot(t *testing.T) string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "runtime.Caller failed")

	root := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(
		filepath.Dir(thisFile))))))
	require.FileExists(t, filepath.Join(root, "taskfile.yml"),
		"repo root resolved from %s looks wrong", thisFile)

	return root
}

// TestSwagGenTasksReproduceCommittedSpecs runs the swag init command of each
// question task from taskfile.yml (with --output redirected to a temp dir) and
// requires the result to be byte-identical to the committed spec. This guards
// the taskfile scan scope (study_platform-2hw: --exclude pointed at the target
// port itself, so regeneration crossed the public and private specs) and the
// idempotence of regeneration. Skipped where swag is not installed (for
// example the alpine builder stage). The committed specs were generated with
// swag v1.16.4; another version may format the output differently.
func TestSwagGenTasksReproduceCommittedSpecs(t *testing.T) {
	swagBin, err := exec.LookPath("swag")
	if err != nil {
		t.Skipf("swag is not installed, skipping regeneration check: %v", err)
	}

	root := repoRoot(t)

	cases := []struct {
		task     string
		specPath string
	}{
		{publicRegenTask, publicSpecRepoRel},
		{privateRegenTask, privateSpecRepoRel},
	}

	for _, tc := range cases {
		t.Run(tc.task, func(t *testing.T) {
			outDir := t.TempDir()
			args := swagInitArgs(t, filepath.Join(root, "taskfile.yml"), tc.task, outDir)

			cmd := exec.Command(swagBin, args...)
			cmd.Dir = filepath.Join(root, "question")
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "swag init from task %s failed: %s", tc.task, out)

			assertSpecBytesEqual(t,
				filepath.Join(root, tc.specPath),
				filepath.Join(outDir, "swagger.json"),
				tc.task)
		})
	}
}

func assertSpecBytesEqual(t *testing.T, committed, generated, task string) {
	t.Helper()

	committedRaw, err := os.ReadFile(committed)
	require.NoError(t, err)
	generatedRaw, err := os.ReadFile(generated)
	require.NoError(t, err)

	if bytes.Equal(committedRaw, generatedRaw) {
		return
	}

	_, committedRouteList := specRoutes(t, committed)
	_, generatedRouteList := specRoutes(t, generated)
	t.Fatalf("committed spec %s differs from the output of task %s;\n"+
		"committed routes:\n  %s\nregenerated routes:\n  %s\n"+
		"regenerate the spec with `task %s` and commit it (study_platform-2hw)",
		committed, task,
		strings.Join(committedRouteList, "\n  "),
		strings.Join(generatedRouteList, "\n  "),
		task)
}

// swagInitArgs extracts the `swag init ...` command of the task from
// taskfile.yml and returns its arguments with --output redirected to outDir,
// so the check never writes into the working tree.
func swagInitArgs(t *testing.T, taskfile, task, outDir string) []string {
	t.Helper()

	raw, err := os.ReadFile(taskfile)
	require.NoError(t, err)

	header := regexp.MustCompile(`^ {4}[A-Za-z0-9_]+:$`)
	inTask := false
	for _, line := range strings.Split(string(raw), "\n") {
		if header.MatchString(line) {
			if inTask {
				break
			}
			inTask = line == "    "+task+":"
			continue
		}
		if !inTask {
			continue
		}
		if idx := strings.Index(line, "swag init"); idx >= 0 {
			fields := strings.Fields(line[idx:])
			args := withOutputDir(fields[1:], outDir)
			require.NotNil(t, args,
				"task %s in %s has no --output flag; refusing to run swag with its default output dir",
				task, taskfile)
			return args
		}
	}

	t.Fatalf("task %s not found or contains no swag init command in %s", task, taskfile)

	return nil
}

func withOutputDir(args []string, outDir string) []string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--output" && i+1 < len(args):
			args[i+1] = outDir
			return args
		case strings.HasPrefix(args[i], "--output="):
			args[i] = "--output=" + outDir
			return args
		}
	}

	return nil
}
