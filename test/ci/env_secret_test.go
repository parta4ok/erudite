package ci

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// Тестовое значение со спецсимволами: кавычки, $, обратные кавычки,
// подстановка команды. Подстановка заведомо безобидна — touch пустого
// файла в песочнице теста (метка показывает, что bash выполнил код из
// значения).
const (
	mailValue = "safe\"mail'v$HOME`bt$(touch pwned_by_mail)end"
	tgValue   = "safe'tg\"v$PATH`bt$(touch pwned_by_tg)end"
)

var (
	exprRe = regexp.MustCompile(`\$\{\{\s*([^}]+?)\s*\}\}`)
	runRe  = regexp.MustCompile(`^(\s*)run:\s*(.*)$`)
	envRe  = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*):\s*(.*?)\s*$`)
	varRe  = regexp.MustCompile(`\$([A-Za-z_][A-Za-z0-9_]*)`)
	// Литеральные вызовы os.Getenv/os.LookupEnv — имя переменной в первых кавычках.
	envNameRe = regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\("([^"]+)"\)`)
)

type runBlock struct {
	file   string
	line   int // 1-based номер строки run:
	script string
}

// render имитирует семантику GitHub Actions: выражение ${{ ... }}
// подставляется в текст скрипта до запуска bash, без экранирования.
func render(s string) string {
	return exprRe.ReplaceAllStringFunc(s, func(m string) string {
		expr := strings.TrimSpace(exprRe.FindStringSubmatch(m)[1])
		switch {
		case strings.Contains(expr, "mail-password"):
			return mailValue
		case strings.Contains(expr, "tg-bot-token"):
			return tgValue
		default:
			return "1.27" // нейтральное значение без спецсимволов
		}
	})
}

func indentOf(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}

// extractRunBlocks достаёт скаляры run: (блочные и однострочные),
// опираясь на отступы YAML.
func extractRunBlocks(file, content string) []runBlock {
	lines := strings.Split(content, "\n")
	var blocks []runBlock
	for i, line := range lines {
		m := runRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		indent, value := m[1], strings.TrimSpace(m[2])
		if value == "" {
			continue
		}
		if value != "|" && value != ">" {
			blocks = append(blocks, runBlock{file, i + 1, value})
			continue
		}
		var body []string
		dedent := -1
		for j := i + 1; j < len(lines); j++ {
			l := lines[j]
			if strings.TrimSpace(l) == "" {
				body = append(body, "")
				continue
			}
			if len(indentOf(l)) <= len(indent) {
				break
			}
			if dedent < 0 {
				dedent = len(indentOf(l))
			}
			body = append(body, l[dedent:])
		}
		blocks = append(blocks, runBlock{file, i + 1, strings.Join(body, "\n")})
	}
	return blocks
}

// stepScope возвращает текст шага (от строки "- ..." до конца шага),
// содержащего run-скрипт со строки runLine (1-based).
func stepScope(content string, runLine int) []string {
	lines := strings.Split(content, "\n")
	i := runLine - 1
	runIndent := len(indentOf(lines[i]))
	stepStart := -1
	for j := i; j >= 0; j-- {
		l := lines[j]
		if len(indentOf(l)) < runIndent && strings.HasPrefix(strings.TrimLeft(l, " \t"), "-") {
			stepStart = j
			break
		}
	}
	if stepStart < 0 {
		return nil
	}
	stepIndent := len(indentOf(lines[stepStart]))
	end := len(lines)
	for j := i + 1; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) != "" && len(indentOf(lines[j])) <= stepIndent {
			end = j
			break
		}
	}
	return lines[stepStart:end]
}

// stepEnv разбирает блок env: шага: имя переменной -> отрендеренное
// значение выражения (как GitHub передаёт его в окружение процесса).
func stepEnv(step []string) map[string]string {
	vars := make(map[string]string)
	envIndent := -1
	for _, l := range step {
		if envIndent >= 0 {
			if strings.TrimSpace(l) == "" {
				continue
			}
			if len(indentOf(l)) <= envIndent {
				break
			}
			m := envRe.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			vars[m[1]] = render(strings.Trim(m[2], `"'`))
			continue
		}
		if strings.HasSuffix(strings.TrimSpace(l), ":") && strings.TrimSpace(l) != "env:" {
			continue
		}
		if strings.TrimSpace(l) == "env:" {
			envIndent = len(indentOf(l))
		}
	}
	return vars
}

func varRefs(script string) []string {
	seen := make(map[string]struct{})
	var names []string
	for _, m := range varRe.FindAllStringSubmatch(script, -1) {
		if _, ok := seen[m[1]]; !ok {
			seen[m[1]] = struct{}{}
			names = append(names, m[1])
		}
	}
	sort.Strings(names)
	return names
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, this, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("не удалось определить путь к исходнику теста")
	}
	return filepath.Join(filepath.Dir(this), "..", "..")
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("чтение %s: %v", path, err)
	}
	return string(b)
}

func ymlFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if ext := filepath.Ext(path); ext == ".yml" || ext == ".yaml" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("обход %s: %v", dir, err)
	}
	sort.Strings(files)
	return files
}

func parseEnv(content string) map[string]string {
	vars := make(map[string]string)
	for _, l := range strings.Split(content, "\n") {
		if l == "" {
			continue
		}
		key, val, _ := strings.Cut(l, "=")
		vars[key] = val
	}
	return vars
}

// TestRunScriptsDoNotInlineExpressions: ни один run-скрипт в .github не
// содержит выражений ${{ ... }} — GitHub подставляет их в текст до
// запуска bash, и спецсимволы значения интерпретируются оболочкой.
// Секреты передаются в шаг через env: и раскрываются как "$VAR".
func TestRunScriptsDoNotInlineExpressions(t *testing.T) {
	for _, f := range ymlFiles(t, filepath.Join(repoRoot(t), ".github")) {
		for _, b := range extractRunBlocks(filepath.Base(f), read(t, f)) {
			if strings.Contains(b.script, "${{") {
				t.Errorf("%s:%d: выражение ${{ ... }} в тексте run-скрипта — оно подставляется в скрипт до запуска bash; передавайте значение через env: шага и раскрывайте как \"$VAR\":\n%s", b.file, b.line, b.script)
			}
		}
	}
}

// TestEnvFileKeepsExactSecretValues: шаг создания .env в composite-действии
// setup-environment обязан записать в .env входы mail-password и
// tg-bot-token байт-в-байт, даже если значение содержит кавычки, $ и
// обратные кавычки, и не должен выполнять оболочку по значению.
// Ключи .env называются так, как переменные читает приложение
// (EMAIL_PASSWORD, TG_BOT_TOKEN).
func TestEnvFileKeepsExactSecretValues(t *testing.T) {
	const action = ".github/actions/setup-environment/action.yml"
	content := read(t, filepath.Join(repoRoot(t), action))
	var targets []runBlock
	for _, b := range extractRunBlocks(action, content) {
		if strings.Contains(b.script, ".env") {
			targets = append(targets, b)
		}
	}
	if len(targets) == 0 {
		t.Fatalf("в %s не найден run-скрипт, пишущий .env", action)
	}

	dir := t.TempDir()
	// Без bash поведенческую часть проверить нельзя: builder-стадия
	// dockerfile — alpine, где его нет; тест обязателен там, где bash есть.
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash не установлен — builder-стадия dockerfile на alpine; поведенческая проверка выполняется там, где bash есть")
	}
	for _, b := range targets {
		script := render(b.script)
		envVars := stepEnv(stepScope(content, b.line))

		// Каждый $VAR, который читает авторский скрипт, должен быть
		// объявлен в env: шага — иначе в CI он раскроется в пустоту.
		for _, name := range varRefs(b.script) {
			if _, ok := envVars[name]; !ok {
				t.Errorf("%s:%d: скрипт читает $%s, но env: шага его не объявляет — в CI значение будет пустым", action, b.line, name)
			}
		}

		cmd := exec.Command(bash, "-e", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), envSlice(envVars)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s:%d: run-скрипт упал при спецсимволах во входах: %v\nвывод:\n%s\nскрипт после подстановки:\n%s", action, b.line, err, out, script)
		}
	}

	got := parseEnv(read(t, filepath.Join(dir, ".env")))
	for key, want := range map[string]string{"EMAIL_PASSWORD": mailValue, "TG_BOT_TOKEN": tgValue} {
		if got[key] != want {
			t.Errorf("%s: %s в .env искажён спецсимволами\n получено: %q\nожидаемо: %q", action, key, got[key], want)
		}
	}
	if marks, _ := filepath.Glob(filepath.Join(dir, "pwned_by_*")); len(marks) > 0 {
		t.Errorf("%s: bash выполнил код из значения секрета (подстановка команды): %v", action, marks)
	}
}

// TestEnvFileProvidesVariablesAppsRead: .env, который собирает шаг
// «Create .env from secrets» действия setup-environment, обязан содержать
// каждую переменную, читаемую сервисами, — иначе переменная не попадает
// в контейнер и сервис падает на старте (notificationhub завершает
// процесс при пустом пароле почты).
func TestEnvFileProvidesVariablesAppsRead(t *testing.T) {
	names := appEnvNames(t)
	if len(names) == 0 {
		t.Fatal("в исходниках сервисов не найдено ни одной читаемой переменной окружения — проверка .env бессмысленна")
	}

	const action = ".github/actions/setup-environment/action.yml"
	content := read(t, filepath.Join(repoRoot(t), action))
	var targets []runBlock
	for _, b := range extractRunBlocks(action, content) {
		if strings.Contains(b.script, ".env") {
			targets = append(targets, b)
		}
	}
	if len(targets) == 0 {
		t.Fatalf("в %s не найден run-скрипт, пишущий .env", action)
	}

	dir := t.TempDir()
	// Без bash поведенческую часть проверить нельзя: builder-стадия
	// dockerfile — alpine, где его нет; тест обязателен там, где bash есть.
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash не установлен — builder-стадия dockerfile на alpine; поведенческая проверка выполняется там, где bash есть")
	}
	for _, b := range targets {
		cmd := exec.Command(bash, "-e", "-c", render(b.script))
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), envSlice(stepEnv(stepScope(content, b.line)))...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s:%d: run-скрипт упал при фиктивных входах: %v\nвывод:\n%s", action, b.line, err, out)
		}
	}

	got := parseEnv(read(t, filepath.Join(dir, ".env")))
	var missing []string
	for _, name := range names {
		if _, ok := got[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		t.Errorf("%s: .env не содержит переменные, которые читает приложение: %v — сервис упадёт на старте; .env собирает шаг «Create .env from secrets» в этом файле, ключ в нём должен называться так, как читает приложение", action, missing)
	}
}

// appEnvNames собирает имена переменных окружения из литеральных вызовов
// os.Getenv/os.LookupEnv в non-test исходниках сервисов. Имена с суффиксом
// _CONFIG_PATH — необязательные переопределения пути конфигурации, .env их
// не обязан предоставлять.
func appEnvNames(t *testing.T) []string {
	t.Helper()
	services := []string{"auth", "question", "reporting", "notificationhub", "toolkit"}
	found := make(map[string]struct{})
	for _, svc := range services {
		err := filepath.WalkDir(filepath.Join(repoRoot(t), svc), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			for _, m := range envNameRe.FindAllStringSubmatch(read(t, path), -1) {
				if name := m[1]; !strings.HasSuffix(name, "_CONFIG_PATH") {
					found[name] = struct{}{}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("обход %s: %v", svc, err)
		}
	}
	names := make([]string, 0, len(found))
	for n := range found {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func envSlice(vars map[string]string) []string {
	out := make([]string, 0, len(vars))
	for k, v := range vars {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}
