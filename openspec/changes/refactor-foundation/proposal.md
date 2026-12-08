# Proposal: refactor-foundation

## Why

Правила архитектуры описаны в AGENTS.md, но не машинализированы (depguard отсутствует, уже есть нарушение adapter → port); у сервисов нет health-проб, а `services:run` стартует приложения до миграций; моки генерируются archived-библиотекой `github.com/golang/mock`; в коде мёртвые сущности и опечатки в идентификаторах; AGENTS.md содержит утверждения, не соответствующие коду. Без этого фундамента остальные changes нельзя надёжно проверять CI и эксплуатировать локально.

## What Changes

- `depguard` в `.golangci.yml` кодирует правила импортов слоёв для всех четырёх сервисов; интерфейс `CommandFactory` переносится из `auth/internal/port` в `cases` (use-case владеет своим интерфейсом), adapter → port исключён; пустой импорт `port/http/public` из Postgres-адаптера question удалён.
- Health: каждый сервис отдаёт `GET /health/live` и `GET /health/ready` (toolkit), compose использует их как healthcheck; миграции PostgreSQL выполняются сервисом в compose, приложения ждут его завершения.
- `go.uber.org/mock` вместо `github.com/golang/mock`; все моки перегенерированы.
- Мёртвый код удалён; опечатки в идентификаторах и именах пакетов исправлены (`CovertToFormat`, `Proccess`, `GetQueueimit`, `forbidded`, пакет `hasher/bcryption`, генератор `google`).
- AGENTS.md, README, CLAUDE.md приведены в соответствие с кодом; taskfile получает алиасы `proto` и `swagger`.

## Capabilities

### New Capabilities

- `service-health`: liveness/readiness эндпоинты всех сервисов и их использование оркестрацией.

### Modified Capabilities

(пусто)

## Impact

- `.golangci.yml`, `go.mod`/`go.sum` (замена мок-библиотеки), все `testdata/` моки
- `toolkit/pkg/httpx`, `toolkit/pkg/port/http`, `toolkit/pkg/port/grpc`, `toolkit/pkg/port/nats` (готовность), wiring `pkg/application` всех сервисов
- auth: `internal/port/command_factory.go` → `cases`, импорты обработчиков и адаптера интроспектора
- question: `internal/adapter/storage/postgres` (удалён импорт port), `generator/crypto_processing`, `unix_time` (удалён)
- reporting: `internal/adapter/representer` (переименования), `pkg/application`
- `docker-compose.yml`, `dockerfile`, `.github/workflows/ci.yml`
- `AGENTS.md`, `readme.md`, `CLAUDE.md`, `taskfile.yml`
- Поведение сервисов не меняется, кроме новых health-эндпоинтов.
