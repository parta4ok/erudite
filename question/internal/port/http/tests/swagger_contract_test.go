package tests_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/parta4ok/kvs/question/internal/port/http/private"
	privateTestdata "github.com/parta4ok/kvs/question/internal/port/http/private/testdata"
	"github.com/parta4ok/kvs/question/internal/port/http/public"
	publicTestdata "github.com/parta4ok/kvs/question/internal/port/http/public/testdata"
	"github.com/parta4ok/kvs/toolkit/pkg/port/http/swaggerassert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	publicSpecRepoRel    = "api/http/v1/question/public/swagger.json"
	privateSpecRepoRel   = "api/http/v1/question/private/swagger.json"
	authSpecRepoRel      = "api/http/v1/auth/swagger.json"
	reportingSpecRepoRel = "api/http/v1/reporting/public/swagger.json"

	publicRegenTask    = "swag_gen_question_public"
	privateRegenTask   = "swag_gen_question_private"
	authRegenTask      = "swag_gen_auth"
	reportingRegenTask = "swag_gen_reporting_public"
)

func TestPublicSwaggerSpecMatchesServedRoutes(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	srv, err := public.New(public.WithService(publicTestdata.NewMockService(ctrl)))
	require.NoError(t, err)

	swaggerassert.AssertSpecMatchesServedRoutes(t,
		publicSpecRepoRel, "question public", publicRegenTask, srv.Routes())
}

func TestPrivateSwaggerSpecMatchesServedRoutes(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	srv, err := private.New(private.WithService(privateTestdata.NewMockService(ctrl)))
	require.NoError(t, err)

	swaggerassert.AssertSpecMatchesServedRoutes(t,
		privateSpecRepoRel, "question private", privateRegenTask, srv.Routes())
}

// TestSwagGenTasksReproduceCommittedSpecs runs the swag init command of each
// swag_gen task from taskfile.yml (from the repository root, with --output
// redirected to a temp dir) and requires the result to be byte-identical to
// the committed spec. This guards the taskfile scan scope (study_platform-2hw:
// --exclude pointed at the target port itself, so regeneration crossed the
// public and private specs) and the idempotence of regeneration. Skipped where
// swag is not installed (for example the alpine builder stage). The committed
// specs were generated with swag v1.16.4 (taskfile var SWAG_VERSION); another
// version may format the output differently.
func TestSwagGenTasksReproduceCommittedSpecs(t *testing.T) {
	swagBin, err := exec.LookPath("swag")
	if err != nil {
		t.Skipf("swag is not installed, skipping regeneration check: %v", err)
	}

	root := swaggerassert.RepoRoot(t)

	cases := []struct {
		task     string
		specPath string
	}{
		{publicRegenTask, publicSpecRepoRel},
		{privateRegenTask, privateSpecRepoRel},
		{authRegenTask, authSpecRepoRel},
		{reportingRegenTask, reportingSpecRepoRel},
	}

	for _, tc := range cases {
		t.Run(tc.task, func(t *testing.T) {
			outDir := t.TempDir()
			args := swagInitArgs(t, filepath.Join(root, "taskfile.yml"), tc.task, outDir)

			cmd := exec.Command(swagBin, args...)
			cmd.Dir = root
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

	_, committedRouteList := swaggerassert.SpecRoutes(t, committed)
	_, generatedRouteList := swaggerassert.SpecRoutes(t, generated)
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
