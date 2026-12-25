package ci

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const workflowCI = ".github/workflows/ci.yml"

// jobScope возвращает строки job из ci.yml — от ключа «<имя>:» с отступом
// раздела jobs до начала следующего ключа того же уровня; nil, если job нет.
func jobScope(content, job string) []string {
	lines := strings.Split(content, "\n")
	start := -1
	for i, l := range lines {
		if len(indentOf(l)) == 4 && strings.TrimSpace(l) == job+":" {
			start = i
			break
		}
	}
	if start < 0 {
		return nil
	}
	end := len(lines)
	for j := start + 1; j < len(lines); j++ {
		if l := lines[j]; strings.TrimSpace(l) != "" && len(indentOf(l)) == 4 {
			end = j
			break
		}
	}
	return lines[start:end]
}

// TestContractsJobChecksGeneratedSpecs: в ci.yml есть job contracts —
// единственный job CI, где ставятся генераторы контрактов и проверяется
// дрейф генератов в api/. Job обязан обойтись без действия
// setup-environment: оно требует секреты и пишет .env, а генераторам
// нужны только Go и Task; версии генераторов объявлены в vars taskfile,
// поэтому в run-скриптах job нет выражений ${{ ... }} и загрузки .env.
func TestContractsJobChecksGeneratedSpecs(t *testing.T) {
	content := read(t, filepath.Join(repoRoot(t), workflowCI))
	job := jobScope(content, "contracts")
	if job == nil {
		t.Fatalf("%s: нет job contracts — дрейф генератов в api/ не проверяется в CI; добавьте job: checkout, Go и Task (версии — как в .github/actions/setup-environment/action.yml), кэш модулей, task contracts:tools, task contracts:check", workflowCI)
	}
	joined := strings.Join(job, "\n")

	if !strings.Contains(joined, "name: Contracts") {
		t.Errorf("%s: job contracts без отображаемого имени «Contracts»", workflowCI)
	}
	for _, banned := range []string{"setup-environment", "secrets."} {
		if strings.Contains(joined, banned) {
			t.Errorf("%s: job contracts использует %q — генераторам не нужны секреты и .env; Go и Task ставятся отдельными шагами с версиями из действия setup-environment", workflowCI, banned)
		}
	}
	for _, task := range []string{"task contracts:tools", "task contracts:check"} {
		if !strings.Contains(joined, task) {
			t.Errorf("%s: в job contracts нет шага «%s» — генераторы не ставятся закреплёнными версиями либо дрейф api/ не проверяется", workflowCI, task)
		}
	}
	for _, b := range extractRunBlocks(workflowCI, joined) {
		if strings.Contains(b.script, "${{") {
			t.Errorf("%s: в run-скрипте job contracts есть выражение ${{ ... }} — GitHub подставляет его в текст до запуска bash; версии генераторов объявлены в vars taskfile и приходят через task", workflowCI)
		}
		if strings.Contains(b.script, ".env") {
			t.Errorf("%s: run-скрипт job contracts трогает .env — job работает без секретов", workflowCI)
		}
	}
}

// TestBuildServicesNeedsContracts: build-services собирает образы из
// коммитнутых генератов api/ (dockerfile: COPY . . затем go build),
// поэтому обязан требовать contracts — иначе образ соберётся из
// устаревших генератов, а сбой найдётся только в L2.
func TestBuildServicesNeedsContracts(t *testing.T) {
	content := read(t, filepath.Join(repoRoot(t), workflowCI))
	job := jobScope(content, "build-services")
	if job == nil {
		t.Fatalf("%s: нет job build-services", workflowCI)
	}
	if !regexp.MustCompile(`(?m)^\s*needs:.*\bcontracts\b`).MatchString(strings.Join(job, "\n")) {
		t.Errorf("%s: job build-services не требует contracts — образы соберутся из генератов, чей дрейф не проверен; добавьте needs: contracts", workflowCI)
	}
}

// TestContractsJobVersionsMatchSetupAction: job contracts не вызывает
// действие setup-environment (его секреты генераторам не нужны) и
// дублирует из него версии Go и Task. Совпадение проверяется, а не
// держится на памяти: другая версия Task или Go в одном из двух мест
// даёт в CI генераты, отличные от тех, что собирают остальные job.
func TestContractsJobVersionsMatchSetupAction(t *testing.T) {
	const action = ".github/actions/setup-environment/action.yml"
	actionContent := read(t, filepath.Join(repoRoot(t), action))
	scope := jobScope(read(t, filepath.Join(repoRoot(t), workflowCI)), "contracts")
	if scope == nil {
		t.Fatalf("%s: нет job contracts", workflowCI)
	}
	job := strings.Join(scope, "\n")

	actionTask, jobTask := taskPinRe.FindString(actionContent), taskPinRe.FindString(job)
	if actionTask == "" || jobTask == "" {
		t.Fatalf("нет установки Task с закреплённой версией: действие %s — %q, job contracts — %q", action, actionTask, jobTask)
	}
	if actionTask != jobTask {
		t.Errorf("версия Task в job contracts (%s) отличается от действия %s (%s) — правьте оба места", jobTask, action, actionTask)
	}

	actionGo := regexp.MustCompile(`(?m)^\s*default:\s*"(\d+\.\d+)"`).FindStringSubmatch(actionContent)
	jobGo := regexp.MustCompile(`(?m)go-version:\s*"(\d+\.\d+)"`).FindStringSubmatch(job)
	if actionGo == nil || jobGo == nil {
		t.Fatalf("не найдена версия Go: действие %s — %v, job contracts — %v", action, actionGo, jobGo)
	}
	if actionGo[1] != jobGo[1] {
		t.Errorf("версия Go в job contracts (%s) отличается от действия %s (%s) — правьте оба места", jobGo[1], action, actionGo[1])
	}
}
