package ci

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// taskPinRe — установка Task командой go install с закреплённой версией.
var taskPinRe = regexp.MustCompile(`go-task/task/v3/cmd/task@v\d+\.\d+\.\d+`)

// TestTaskInstallPinned: установка Task в CI не ходит в сценарий
// taskfile.dev/install.sh и releases/latest (сбой GitHub ронял все job,
// study_platform-dro) — версия закреплена в действии setup-environment,
// откуда task получают все job, где он запускается.
func TestTaskInstallPinned(t *testing.T) {
	const action = ".github/actions/setup-environment/action.yml"
	content := read(t, filepath.Join(repoRoot(t), action))

	pinned := false
	for _, b := range extractRunBlocks(action, content) {
		if taskPinRe.MatchString(b.script) {
			pinned = true
		}
	}
	if !pinned {
		t.Errorf("%s: нет команды установки Task с закреплённой версией "+
			"(go install github.com/go-task/task/v3/cmd/task@vX.Y.Z): "+
			"сценарий taskfile.dev/install.sh ходит в releases/latest, "+
			"его сбой роняет все job", action)
	}

	for _, f := range ymlFiles(t, filepath.Join(repoRoot(t), ".github")) {
		base := filepath.Base(f)
		for _, b := range extractRunBlocks(base, read(t, f)) {
			if strings.Contains(b.script, "taskfile.dev/install.sh") {
				t.Errorf("%s:%d: установка Task через taskfile.dev/install.sh — "+
					"внешние зависимости без закреплённой версии; ставьте "+
					"go install github.com/go-task/task/v3/cmd/task@vX.Y.Z "+
					"в setup-environment", base, b.line)
			}
			if strings.Contains(b.script, "releases/latest") {
				t.Errorf("%s:%d: зависимость от releases/latest без закреплённой "+
					"версии Task — сбой GitHub роняет все job", base, b.line)
			}
		}
	}
}
