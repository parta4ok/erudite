package ci

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// spacedValue — значение с пробелами (в том числе сдвоенными), глоб-символом
// * и скобками: загрузчик не должен делить его на слова и раскрывать глоб.
const spacedValue = "two  words and a * () glob"

// envLoadLineRe — строка вида «<загрузчик> && go test …»: в taskfile это
// элемент списка «- <загрузчик> && go test …», в ci.yml — строка run-блока.
var envLoadLineRe = regexp.MustCompile(`^\s*(?:-\s+)?(.*?)\s*&&\s*go test\b`)

// envLoadPlaces — закреплённый список мест, где перед go test загружается
// .env. Контракт для разработчика: место остаётся однострочным
// «<загрузчик> && go test …». Исчезновение места или появление нового —
// изменение контракта: тест падает, список актуализируется вместе с ним.
var envLoadPlaces = []struct {
	file string // путь от корня репозитория
	want int    // сколько мест загрузки ожидается в файле
	desc string // где именно в файле искать место
}{
	{".github/workflows/ci.yml", 1, "job test-l2, шаг «Run L2 tests»"},
	{"taskfile.yml", 2, "задачи l1_test и l2_test"},
}

type envLoadSite struct {
	file   string // путь от корня репозитория
	line   int // 1-based номер строки
	loader string
}

// findEnvLoadSites обходит .github/**/*.yml и taskfile.yml и возвращает
// строки загрузки .env, стоящие перед go test.
func findEnvLoadSites(t *testing.T) []envLoadSite {
	t.Helper()
	root := repoRoot(t)
	var rels []string
	for _, f := range ymlFiles(t, filepath.Join(root, ".github")) {
		rel, err := filepath.Rel(root, f)
		if err != nil {
			t.Fatalf("путь %s вне корня репозитория: %v", f, err)
		}
		rels = append(rels, rel)
	}
	rels = append(rels, "taskfile.yml")

	var sites []envLoadSite
	for _, rel := range rels {
		for i, line := range strings.Split(read(t, filepath.Join(root, rel)), "\n") {
			m := envLoadLineRe.FindStringSubmatch(line)
			if m == nil || !strings.Contains(m[1], ".env") {
				continue
			}
			sites = append(sites, envLoadSite{file: rel, line: i + 1, loader: m[1]})
		}
	}
	return sites
}

// quoteShort — укороченное %q-представление для диагностик: при баге
// «значением» может оказаться многострочный вывод самого загрузчика
// (export без аргументов печатает все переменные окружения) — целиком
// его в лог теста выводить нельзя.
func quoteShort(s string) string {
	const limit = 48
	q := fmt.Sprintf("%q", s)
	if len(q) <= limit {
		return q
	}
	return fmt.Sprintf("%s… (всего %d байт)", q[:limit], len(s))
}

// TestEnvExportLoaderPassesExactValues: каждое место загрузки .env перед
// go test (ci.yml, taskfile.yml) обязано передать переменные следующей за
// ним команде байт-в-байт — включая пробелы, кавычки, $, обратные кавычки,
// * и скобки — и ничего не исполнять из значения; пустые строки и
// комментарии пропускаются.
func TestEnvExportLoaderPassesExactValues(t *testing.T) {
	sites := findEnvLoadSites(t)

	counts := make(map[string]int)
	for _, s := range sites {
		counts[s.file]++
	}
	for _, p := range envLoadPlaces {
		if counts[p.file] != p.want {
			t.Errorf("%s: ожидалось мест загрузки .env перед go test: %d (%s), найдено: %d — место исчезло либо добавлено новое; контракт — однострочная форма «<загрузчик> && go test …», при её изменении актуализируйте envLoadPlaces в этом тесте", p.file, p.want, p.desc, counts[p.file])
		}
		delete(counts, p.file)
	}
	for f, n := range counts {
		t.Errorf("%s: неожидаемое место загрузки .env перед go test (%d шт.) — его нет в списке envLoadPlaces; добавьте его туда", f, n)
	}

	// Без bash поведенческую часть проверить нельзя; тест обязателен там,
	// где bash есть (CI, macOS, Linux).
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash не установлен — поведенческая проверка выполняется там, где bash есть")
	}
	for _, s := range sites {
		checkLoaderPassesExactValues(t, bash, s)
	}
}

func checkLoaderPassesExactValues(t *testing.T, bash string, s envLoadSite) {
	t.Helper()

	dir := t.TempDir()
	// Фиктивный .env: значение-образец теста 7dp (кавычки, $, обратные
	// кавычки, подстановка команды) плюс значение с пробелами и глобусом;
	// комментарий и пустая строка загрузчиком пропускаются.
	content := strings.Join([]string{
		"ENV_EXPORT_MAIL=" + mailValue,
		"ENV_EXPORT_SPACED=" + spacedValue,
		"# комментарий — загрузчик должен его пропустить",
		"",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0o600); err != nil {
		t.Fatalf("запись .env в песочницу: %v", err)
	}

	// Минимальное окружение: загрузчику нужен только PATH; пустые HOME и
	// прочие переменные делают диагностику детерминированной.
	script := s.loader + `; printf '%s\0' "$ENV_EXPORT_MAIL" "$ENV_EXPORT_SPACED"`
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(bash, "-c", script)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Errorf("%s:%d: загрузчик уронил оболочку: %v\nstderr:\n%s\nзагрузчик: %s", s.file, s.line, err, stderr.String(), s.loader)
		return
	}

	parts := bytes.Split(stdout.Bytes(), []byte{0})
	if len(parts) != 3 { // два значения плюс пустой хвост после завершающего \0
		t.Fatalf("%s:%d: устройство проверки: ожидалось 3 NUL-разделённых поля, получено %d", s.file, s.line, len(parts))
	}
	for _, tc := range []struct{ name, got, want string }{
		{"ENV_EXPORT_MAIL", string(parts[0]), mailValue},
		{"ENV_EXPORT_SPACED", string(parts[1]), spacedValue},
	} {
		if tc.got != tc.want {
			t.Errorf("%s:%d: %s доходит до go test искажённой\n получено: %s\nожидаемо: %s\nзагрузчик: %s", s.file, s.line, tc.name, quoteShort(tc.got), quoteShort(tc.want), s.loader)
		}
	}
	if marks, _ := filepath.Glob(filepath.Join(dir, "pwned_by_*")); len(marks) > 0 {
		t.Errorf("%s:%d: bash исполнил код из значения секрета (подстановка команды): %v", s.file, s.line, marks)
	}
}
