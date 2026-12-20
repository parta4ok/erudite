# Design: refactor-foundation

## Context

Слои по AGENTS.md: `entities` → `cases` → `ports`/`adapters`, wiring в `pkg/application`. depguard не настроен; `question/.../storage/postgres` импортирует `internal/port/http/public` (пустой импорт), `auth/internal/adapter/introspector` импортирует `internal/port` ради интерфейса `CommandFactory`. Моки — `github.com/golang/mock` (archived). Health-эндпоинтов нет; compose поднимает приложения до миграций.

## Goals / Non-Goals

- Goal: правила импортов падают в CI, а не в ревью.
- Goal: оркестратор и разработчик видят жив ли сервис и готов ли он.
- Goal: убрать мёртвый код и опечатки в идентификаторах до масштабных изменений, чтобы диффы последующих changes не смешивались с переименованиями.
- Non-goal: изменение бизнес-поведения, контрактов HTTP/gRPC/событий, схемы конфигурации (`unify-config-observability`), метрики.

## Decisions

### D1: depguard — правила по слоям

| Слой | Разрешено |
|---|---|
| `internal/entities` | stdlib, `github.com/pkg/errors` |
| `internal/cases` | stdlib, `pkg/errors`, `internal/entities`, `internal/cases/common`, `toolkit/pkg/tracer` |
| `internal/port` | как `cases` + `pkg/dto`, toolkit |
| `internal/adapter` | как `port`, но без `internal/port` и `pkg/application` |

Тестовые файлы depguard не проверяет. `depguard` включается в `linters.enable`, нарушения — ошибка CI. Существующее исключение для `uuid` в entities не нужно: в коде его нет.

### D2: `CommandFactory` переезжает в `cases`

Интерфейс, реализуемый `cases` и потребляемый обработчиками и адаптером интроспектора, принадлежит use-case слою. `internal/port` остаётся для интерфейсов, ориентированных на обработчики (`Service`, `MessageService`). Мок `testdata/command_factory.go` регенерируется под новый пакет.

### D3: Health в toolkit, проверки — в wiring

`httpx` предоставляет обработчики live/ready; `httpport.Port` регистрирует `/health/live` и `/health/ready` до middleware аутентификации. Readiness — замыкание `func(ctx) error`, передаваемое через `httpport.WithReadinessCheck`; wiring сервиса собирает проверки из портов, владеющих соединениями (`postgres.Storage.Ping`, `natsport.Port.Ready`, gRPC health-check клиента auth). gRPC-сервер auth регистрирует `grpc_health_v1`.

### D4: Миграции как сервис compose

Сервис `postgres-migrate` (образ `migrate/migrate`, оба набора миграций, профили `services`, `l1`, `l2`); приложения и L1-профиль зависят от `service_completed_successfully`. Taskfile-задачи миграций остаются для локального запуска без compose.

### D5: `go.uber.org/mock`

Drop-in замена: те же флаги `mockgen`, путь импорта `go.uber.org/mock/gomock`. Все `//go:generate` обновляются, моки регенерируются, `github.com/golang/mock` удаляется из `go.mod`.

### D6: Переименования — только идентификаторы и пакеты

Таблица переименований фиксируется в tasks.md (опечатки, вводящие в заблуждение имена пакетов). Публичные контракты (JSON, proto, subject) не меняются.

## Risks / Trade-offs

- **Большой механический дифф** — ограничен одним change, без смешения с поведенческими изменениями; ревью по задачам, а не целиком.
- **Readiness зависит от статуса соединений, создаваемых в `Start`** — до `Start` проверка возвращает ошибку → 503, что корректно для оркестратора.
- **Compose-сервис миграций дублирует taskfile** — осознанно: compose для стенда, taskfile для локального запуска и CI.
