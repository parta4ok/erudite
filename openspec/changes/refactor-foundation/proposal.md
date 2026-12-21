# Proposal: refactor-foundation

## Why

Фундамент, на котором стоят остальные changes программы: правила архитектуры не проверяются машиной, сервисы не сообщают о своём состоянии, стенд стартует в неверном порядке, а документация утверждает то, чего в коде нет. Все утверждения сверены с кодом на `672c6ca`.

**Границы слоёв не машинализированы.** `AGENTS.md:149` заявляет, что правила импортов проверяет `depguard`, но в `.golangci.yml` его нет (`linters.enable`, строки 15–29). Нарушения уже есть: адаптер `auth/internal/adapter/introspector/command_introspector.go:7` импортирует `auth/internal/port` ради интерфейса `CommandFactory` (`auth/internal/port/command_factory.go:8`); `question/internal/adapter/storage/postgres/storage.go:21` импортирует `internal/port/http/public` пустым импортом без единого использования.

**Сервисы не сообщают о состоянии.** `toolkit/pkg/port/http/http_port.go` регистрирует только бизнес-маршруты (строки 83–89); у контейнеров приложений в `docker-compose.yml` нет `healthcheck` (строки 88–152). При этом `pgxpool.New` не устанавливает соединение (`auth/.../storage/postgres/storage.go:52`, `question/.../storage/postgres/storage.go:71`): сервис стартует и остаётся живым при недоступной базе — состояние «процесс жив, зависимость недоступна» сегодня ненаблюдаемо.

**Приложения стартуют раньше миграций.** `task services:run` поднимает compose и только затем вызывает `task postgres:migrate:up` на хосте (`taskfile.yml:96–97`); то же в `services:restart` (108–109), `l1_test` (115–116), `l2_test` (125–126) и в job L2 (`.github/workflows/ci.yml:110–111`). Вызов мигратора на хосте сразу за `up -d` не гарантирует готовность PostgreSQL.

**Моки генерируются архивной библиотекой.** `go.mod:10` — `github.com/golang/mock v1.6.0`; репозиторий архивирован, сопровождаемая ветка — `go.uber.org/mock`. В проекте 27 директив `//go:generate mockgen` и 51 файл с импортом `gomock`; один мок (`notificationhub/internal/cases/testdata/auth_client.go`) остался от удалённого интерфейса.

**Мёртвый код и опечатки.** Неиспользуемые: пакет `question/internal/adapter/generator/unix_time`, константы, методы конфигов, ключи `deployment/*.yaml`, шесть недостижимых проверок `pgx.ErrNoRows` после `Query` (полный перечень — `design.md`, D4). Опечатки в идентификаторах (`CovertToFormat`, `GetQueueimit`, `Proccess`, пакеты `bcryption`, `google`) и в сообщениях — полная таблица в `design.md`, D5.

**Документация расходится с кодом.** `AGENTS.md:146` называет долгом `uuid` в `auth/internal/entities/dynamic_registration.go` — в production-коде `entities` всех сервисов импортирует только `github.com/pkg/errors`; `AGENTS.md:132` ссылается на `task proto` и `task swagger`, которых нет (есть `grpc:generate` и `swag_gen`); `AGENTS.md:159` заявляет 100% coverage для `entities`/`cases` — по unit-тестам это, например, 10.0% и 81.6% для auth; `readme.md:83` указывает Go 1.25 при `go 1.27` в `go.mod`; `CLAUDE.md:65–81` содержит шаблонные заглушки.

**Образы собираются на плавающих тегах.** `dockerfile:1, 33–51` и `toolkit/nats/migrations/dockerfile:2, 13`: `alpine:latest` и `golang:1.27-alpine` без патч-версии — сборка одного коммита в разные дни даёт разные образы.

**Параллельность L2 не учитана.** В `test/l2` 18 из 22 тестов верхнего уровня вызывают `t.Parallel()`; новые тесты, останавливающие контейнеры стенда, безопасны только оставаясь последовательными (`design.md`, Context).

## What Changes

- **depguard** в `.golangci.yml` кодирует правила импортов `AGENTS.md` для всех четырёх сервисов, включая изоляцию `port` и `adapter`; `CommandFactory` переносится из `auth/internal/port` в `cases`; пустой импорт из Postgres-адаптера question удаляется.
- **Health.** Каждый сервис получает отдельный порт состояния в toolkit (`toolkit/pkg/port/health`): `GET /health/live` и `GET /health/ready` вне бизнес-портов и их middleware; readiness проверяет зависимости сервиса, сервисная зависимость — по её живости; бизнес-порты проверок состояния не отдают. Механизм одинаков для всех четырёх сервисов, включая notificationhub без HTTP-порта. Docker Compose считает контейнер здоровым по `/health/ready`.
- **Миграции.** Миграции PostgreSQL выполняет сервис `postgres-migrate` в compose; приложения, использующие базу, ждут его успешного завершения; в профиле без приложений миграторы запускаются отдельными `run --rm`; команды taskfile и CI больше не вызывают мигратор на хосте.
- **Моки.** `github.com/golang/mock` заменяется на `go.uber.org/mock v0.6.0`; все 27 моков регенерируются; мок без интерфейса удаляется.
- **Мёртвый код и ошибки.** Удаляются неиспользуемые пакеты, константы, методы, ключи конфигурации и недостижимые ветки; `ErrReportingServiceStopped` переезжает из `cases` в `entities`.
- **Переименования.** Опечатки в идентификаторах, именах пакетов и сообщениях исправляются по таблице `design.md` (D5).
- **Базовые образы.** `alpine:latest` и `golang:1.27-alpine` заменяются закреплёнными версиями в обоих dockerfile; порядок обновления записывается в `AGENTS.md`.
- **Документация и taskfile.** `AGENTS.md`, `readme.md`, `CLAUDE.md` и затронутые разделы `question/docs` приводятся в соответствие с кодом; taskfile получает алиасы `proto` и `swagger`.

Правила импортов, замена моков, миграции как сервис compose, закрепление тегов образов и переименования спекой не покрываются: это свойство сборки и структуры кода, а не поведения (прецедент — `harden-tests`, `skip_specs`). Их трассировка — бриф `study_platform-kkk.2` и этот proposal.

Решения владельца (О1, О2, З1–З4) приняты 2026-12-21 — `design.md`, раздел «Решения владельца».

## Capabilities

### New Capabilities

- `service-health`: проверки состояния сервисов (порт проверок состояния, liveness, readiness, состав проверок) и их использование оркестрацией стенда — признание контейнера здоровым, порядок запуска после миграций, отказные ветки команды поднятия.

### Modified Capabilities

(пусто)

## Impact

- **toolkit**: `pkg/port/health` (новый пакет: порт состояния, интерфейс `Checker`, зонд живости), `pkg/port/nats` и `pkg/broker/nats/publisher` (`Ready`), `pkg/cron` (переименование). `pkg/port/http`, `pkg/port/grpc`, `pkg/httpx` и клиенты `auth`/`question` не меняются.
- **wiring** всех сервисов: `auth/pkg/application`, `question/pkg/application`, `reporting/pkg/application`, `notificationhub/pkg/application`; адаптеры `auth/.../storage/postgres`, `question/.../storage/postgres` (`Ready`); `*/internal/adapter/config` и `deployment/*.yaml` всех четырёх сервисов (порт состояния), а в question и reporting — адреса состояния зависимостей.
- **auth**: `internal/port/command_factory.go` → `internal/cases`; импорты `internal/port/http/public`, `internal/port/grpc/private`, `internal/adapter/introspector`, `pkg/application`; тесты этих пакетов переключаются на мок `internal/cases/testdata`.
- **Инфраструктура разработки**: `.golangci.yml`, `go.mod`/`go.sum`, 27 файлов моков в `*/testdata/` и 23 тестовых файла с импортом `gomock`; `docker-compose.yml`, `taskfile.yml`, `.github/workflows/ci.yml`, `.github/actions/setup-environment/action.yml`; `dockerfile` и `toolkit/nats/migrations/dockerfile` (теги базовых образов).
- **Документация**: `AGENTS.md`, `readme.md`, `CLAUDE.md`, `question/docs/DEVELOPMENT.md`, `question/docs/DEPLOYMENT.md`, новый `docs/adr/service-health.md`.
- **Контракты**: `api/` не меняется — проверки состояния не входят в бизнес-спецификации HTTP и gRPC. Внешнее поведение меняется появлением порта состояния у каждого сервиса, порядком старта стенда и тем, что команды стенда завершаются с ненулевым кодом при неготовности или ошибке миграций.
- **Зависимости**: `go.mod` — вместо `github.com/golang/mock v1.6.0` становится `go.uber.org/mock v0.6.0`, косвенные зависимости не добавляются; compose использует образ `migrate/migrate:v4.17.1`.
- **Вне скоупа**: изоляция и структура L2 (`study_platform-kkk.8`), типизированные конфиги и гигиена логов (`study_platform-kkk.7`), полная замена документации (`study_platform-kkk.9`), мигратор NATS `down` (`study_platform-87l`), секреты в CI action (`study_platform-7dp`), дефект значений по умолчанию `toolkit/pkg/auth/client.New` (`study_platform-ao3`), непривилегированный пользователь в образах (`study_platform-mp3`).
