//go:build KVS_TEST_L2

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Тесты порта состояния стенда. Файл строго последовательный, включая подтесты:
// тесты останавливают и поднимают контейнеры, а параллельные бизнес-тести L2
// доигрываются только после последовательных. Восстановление зависимостей —
// в t.Cleanup, ожидание состояний — поллингом с дедлайном, без фиксированных
// пауз. Порядок объявлений тестов значения не имеет: каждый тест приводит
// стенд в нужное состояние сам и не читает отметки предыдущих подъёмов.

const (
	authHealthBase         = "http://localhost:8060"
	questionHealthBase     = "http://localhost:8061"
	reportingHealthBase    = "http://localhost:8062"
	notificationHealthBase = "http://localhost:8063"

	healthDegradedTimeout = 30 * time.Second
	healthRestoreTimeout  = 60 * time.Second
	healthPollStep        = 500 * time.Millisecond
)

var healthBases = []string{
	authHealthBase,
	questionHealthBase,
	reportingHealthBase,
	notificationHealthBase,
}

var healthClient = &http.Client{Timeout: 10 * time.Second}

type healthResponse struct {
	Status       string   `json:"status"`
	Dependencies []string `json:"dependencies"`
}

// fetchHealth выполняет GET без заголовка авторизации и разбирает тело как
// тело проверок состояния; не-JSON тело не ошибка — status остаётся пустым.
func fetchHealth(url string) (int, healthResponse, error) {
	resp, err := healthClient.Get(url)
	if err != nil {
		return 0, healthResponse{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, healthResponse{}, err
	}

	var body healthResponse
	_ = json.Unmarshal(raw, &body)
	return resp.StatusCode, body, nil
}

func probeLiveOK(base string) error {
	code, body, err := fetchHealth(base + "/health/live")
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("GET %s/health/live: код %d, want 200", base, code)
	}
	if body.Status != "ok" {
		return fmt.Errorf("GET %s/health/live: status %q, want %q", base, body.Status, "ok")
	}
	return nil
}

func probeReadyOK(base string) error {
	code, body, err := fetchHealth(base + "/health/ready")
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("GET %s/health/ready: код %d, want 200", base, code)
	}
	if body.Status != "ok" {
		return fmt.Errorf("GET %s/health/ready: status %q, want %q", base, body.Status, "ok")
	}
	return nil
}

func probeReadyDegraded(base, dependency string) error {
	code, body, err := fetchHealth(base + "/health/ready")
	if err != nil {
		return err
	}
	if code != http.StatusServiceUnavailable {
		return fmt.Errorf("GET %s/health/ready: код %d, want 503", base, code)
	}
	if body.Status != "degraded" {
		return fmt.Errorf("GET %s/health/ready: status %q, want %q", base, body.Status, "degraded")
	}
	if !slices.Contains(body.Dependencies, dependency) {
		return fmt.Errorf("GET %s/health/ready: dependencies %v без %q", base, body.Dependencies, dependency)
	}
	return nil
}

// compose-команды выполняются из корня репозитория: иначе compose вычислит
// другое имя проекта и не найдёт контейнеры стенда.
func repoRoot(t *testing.T) string {
	t.Helper()

	wd, err := os.Getwd()
	require.NoError(t, err)

	root := filepath.Join(wd, "..", "..")
	_, err = os.Stat(filepath.Join(root, "docker-compose.yml"))
	require.NoErrorf(t, err, "корень репозитория не найден над %s", wd)
	return root
}

func runCompose(t *testing.T, args ...string) string {
	t.Helper()

	cmd := exec.Command("docker", append([]string{"compose", "--profile", "l2"}, args...)...)
	cmd.Dir = repoRoot(t)
	out, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "docker compose %s: %s", strings.Join(args, " "), out)
	return string(out)
}

// containerID адресует контейнеры по ID: у приложений нет container_name.
// Флаг -a охватывает завершившиеся одноразовые сервисы (миграторы).
func containerID(t *testing.T, service string) string {
	t.Helper()

	out := strings.TrimSpace(runCompose(t, "ps", "-aq", service))
	id, _, _ := strings.Cut(out, "\n")
	require.NotEmptyf(t, id, "у сервиса %s нет контейнера", service)
	return id
}

func inspectField(t *testing.T, id, goTemplate string) string {
	t.Helper()

	out, err := exec.Command("docker", "inspect", "--format", goTemplate, id).Output()
	require.NoErrorf(t, err, "docker inspect --format %q %s", goTemplate, id)
	return strings.TrimSpace(string(out))
}

// probeContainerHealth — неблокирующая проверка для поллинга: до появления
// healthcheck у приложения (задача 5.4) inspect .State.Health падает ошибкой.
func probeContainerHealth(id, want string) error {
	out, err := exec.Command("docker", "inspect", "--format", "{{.State.Health.Status}}", id).CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker inspect %s: %v: %s", id, err, out)
	}
	if status := strings.TrimSpace(string(out)); status != want {
		return fmt.Errorf("контейнер %s: health %q, want %q", id, status, want)
	}
	return nil
}

func waitFor(t *testing.T, limit time.Duration, what string, probe func() error) {
	t.Helper()

	deadline := time.Now().Add(limit)
	var last error
	for {
		if last = probe(); last == nil {
			return
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("%s: не достигнуто за %s, последняя ошибка: %v", what, limit, last)
		}
		time.Sleep(healthPollStep)
	}
}

func waitForAllReady(t *testing.T) {
	t.Helper()
	for _, base := range healthBases {
		waitFor(t, healthRestoreTimeout, "готовность "+base, func() error {
			return probeReadyOK(base)
		})
	}
}

func stopService(t *testing.T, service string) {
	t.Helper()
	runCompose(t, "stop", service)
}

func startService(t *testing.T, service string) {
	t.Helper()
	runCompose(t, "start", service)
}

// SH «Порт проверок состояния»: «Бизнес-порт не отдаёт проверки состояния».
// Тест-охрана: зелёный и до wiring порта состояния, и после него.
func TestHealthBusinessPorts(t *testing.T) {
	businessPorts := []struct {
		name     string
		base     string
		wantCode int
	}{
		{"auth :8090", "http://localhost:8090", http.StatusUnauthorized},
		{"question :8080", "http://localhost:8080", http.StatusUnauthorized},
		{"question приватный :8081", "http://localhost:8081", http.StatusNotFound},
		{"reporting :8070", "http://localhost:8070", http.StatusUnauthorized},
	}

	for _, port := range businessPorts {
		for _, path := range []string{"/health/live", "/health/ready"} {
			code, body, err := fetchHealth(port.base + path)
			require.NoErrorf(t, err, "%s: GET %s", port.name, path)
			require.Equalf(t, port.wantCode, code, "%s: GET %s", port.name, path)
			require.NotEqualf(t, "ok", body.Status, "%s: GET %s отдал тело проверок состояния: %+v", port.name, path, body)
			require.NotEqualf(t, "degraded", body.Status, "%s: GET %s отдал тело проверок состояния: %+v", port.name, path, body)
		}
	}
}

// SH «Liveness»: «Процесс запущен»; SH «Readiness»: «Все проверки успешны».
func TestHealthLiveAndReady(t *testing.T) {
	for _, base := range healthBases {
		code, body, err := fetchHealth(base + "/health/live")
		require.NoErrorf(t, err, "%s: GET /health/live", base)
		require.Equalf(t, http.StatusOK, code, "%s: GET /health/live", base)
		require.Equalf(t, "ok", body.Status, "%s: GET /health/live", base)

		code, body, err = fetchHealth(base + "/health/ready")
		require.NoErrorf(t, err, "%s: GET /health/ready", base)
		require.Equalf(t, http.StatusOK, code, "%s: GET /health/ready", base)
		require.Equalf(t, "ok", body.Status, "%s: GET /health/ready", base)
	}
}

// SH «Readiness»: «База данных недоступна», «Зависимость восстановилась»;
// SH «Состав проверок готовности»: «Отказ зависимости не распространяется каскадом».
func TestHealthPostgresDown(t *testing.T) {
	waitForAllReady(t)

	stopService(t, "postgres")
	t.Cleanup(func() {
		startService(t, "postgres")
		waitForAllReady(t)
	})

	waitFor(t, healthDegradedTimeout, "auth деградирован по postgres", func() error {
		return probeReadyDegraded(authHealthBase, "postgres")
	})
	waitFor(t, healthDegradedTimeout, "question деградирован по postgres", func() error {
		return probeReadyDegraded(questionHealthBase, "postgres")
	})

	// Каскад не распространяется: reporting видит живость question, а не его готовность.
	require.NoError(t, probeReadyOK(reportingHealthBase), "reporting не деградирует от чужой базы")
	require.NoError(t, probeReadyOK(notificationHealthBase), "notificationhub не зависит от postgres")
	require.NoError(t, probeLiveOK(questionHealthBase), "живость question не зависит от postgres")

	startService(t, "postgres")
	waitForAllReady(t)
}

// SH «Readiness»: «Брокер недоступна»; SH «Liveness»: «Зависимость недоступна»;
// SH «Оркестрация»: «Контейнер приложения unhealthy» — в том же тесте.
func TestHealthNatsDown(t *testing.T) {
	waitForAllReady(t)

	stopService(t, "nats")
	t.Cleanup(func() {
		startService(t, "nats")
		waitForAllReady(t)
	})

	for _, base := range healthBases {
		waitFor(t, healthDegradedTimeout, "готовность деградирована по nats: "+base, func() error {
			return probeReadyDegraded(base, "nats")
		})
	}

	for _, base := range healthBases {
		require.NoErrorf(t, probeLiveOK(base), "%s: живость не зависит от nats", base)
	}

	authID := containerID(t, "auth_app")
	waitFor(t, healthRestoreTimeout, "контейнер auth_app unhealthy", func() error {
		return probeContainerHealth(authID, "unhealthy")
	})
	require.Equal(t, "true", inspectField(t, authID, "{{.State.Running}}"), "контейнер auth_app остаётся запущенным")
}

// SH «Readiness»: «Сервис-зависимость не отвечает» — зависимость auth.
func TestHealthAuthServiceDown(t *testing.T) {
	waitForAllReady(t)

	stopService(t, "auth_app")
	t.Cleanup(func() {
		startService(t, "auth_app")
		waitForAllReady(t)
	})

	waitFor(t, healthDegradedTimeout, "question деградирован по auth", func() error {
		return probeReadyDegraded(questionHealthBase, "auth")
	})
	waitFor(t, healthDegradedTimeout, "reporting деградирован по auth", func() error {
		return probeReadyDegraded(reportingHealthBase, "auth")
	})

	require.NoError(t, probeReadyOK(notificationHealthBase), "notificationhub не зависит от auth")
}

// SH «Readiness»: «Сервис-зависимость не отвечает» — зависимость question.
func TestHealthQuestionServiceDown(t *testing.T) {
	waitForAllReady(t)

	stopService(t, "question_app")
	t.Cleanup(func() {
		startService(t, "question_app")
		waitForAllReady(t)
	})

	waitFor(t, healthDegradedTimeout, "reporting деградирован по question", func() error {
		return probeReadyDegraded(reportingHealthBase, "question")
	})

	require.NoError(t, probeReadyOK(authHealthBase), "auth не зависит от question")
	require.NoError(t, probeReadyOK(notificationHealthBase), "notificationhub не зависит от question")
}

// SH «Оркестрация использует готовность»: «Старт стенда». Без подготовки:
// поллингом, потому что тесты выше могли только что восстановить контейнеры,
// и они проходят состояние starting.
func TestStandHealthy(t *testing.T) {
	for _, service := range []string{"auth_app", "question_app", "reporting_app", "notificationhub_app"} {
		id := containerID(t, service)
		waitFor(t, healthRestoreTimeout, service+" healthy", func() error {
			return probeContainerHealth(id, "healthy")
		})
	}

	migratorID := containerID(t, "postgres-migrate")
	require.Equal(t, "0", inspectField(t, migratorID, "{{.State.ExitCode}}"), "postgres-migrate должен завершиться с кодом 0")
}

// SH «Миграции до старта приложений»: «Миграции применены до старта приложений».
// Форма — stop обоих зависимых приложений и один up --wait — сама приводит их
// в состояние «после одного запуска»: start зависимого приложения перезапускает
// миграторы, поэтому отметки первого подъёма стенда не читаются. Стенд остаётся
// поднятым, отдельное восстановление не нужно.
func TestStandMigrationsBeforeApps(t *testing.T) {
	runCompose(t, "stop", "auth_app", "question_app")
	runCompose(t, "up", "-d", "--wait", "--wait-timeout", "120")

	migratorID := containerID(t, "postgres-migrate")
	require.Equal(t, "0", inspectField(t, migratorID, "{{.State.ExitCode}}"), "postgres-migrate должен завершиться с кодом 0")

	finishedAt, err := time.Parse(time.RFC3339Nano, inspectField(t, migratorID, "{{.State.FinishedAt}}"))
	require.NoError(t, err)

	for _, service := range []string{"auth_app", "question_app"} {
		id := containerID(t, service)
		startedAt, err := time.Parse(time.RFC3339Nano, inspectField(t, id, "{{.State.StartedAt}}"))
		require.NoErrorf(t, err, "%s: State.StartedAt", service)
		// Отметки сравниваются как время: docker inspect отдаёт RFC3339Nano без
		// завершающих нулей, лексикографическое сравнение строк лжётся.
		require.Falsef(t, finishedAt.After(startedAt),
			"postgres-migrate завершился %s позже старта %s %s", finishedAt, service, startedAt)
	}
}
