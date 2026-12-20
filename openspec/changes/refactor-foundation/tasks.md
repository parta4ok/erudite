# Tasks: refactor-foundation

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

## 1. depguard и границы слоёв

- [ ] 1.1 `.golangci.yml`: включить `depguard` с правилами из design D1 для `auth`, `question`, `reporting`, `notificationhub` (общий шаблон по `internal/<layer>`)
- [ ] 1.2 `auth/internal/port/command_factory.go` → `cases/command_factory.go` (интерфейс `cases.CommandFactory`); обновить импорты `port/http/public`, `port/grpc/private`, `adapter/introspector`; удалить старый файл и мок, регенерировать мок в `cases/testdata`
- [ ] 1.3 `question/internal/adapter/storage/postgres/storage.go`: удалить пустой импорт `internal/port/http/public`; если он нужен для `swag` — перенести аннотации в `doc.go` порта
- [ ] 1.4 Проверка: временный запрещённый импорт в `entities` → `task lint` падает с сообщением depguard; после отката — зелёный

## 2. Моки

- [ ] 2.1 `go.mod`: `github.com/golang/mock` → `go.uber.org/mock`; обновить все `//go:generate mockgen` (путь `go.uber.org/mock/mockgen`) и импорты `gomock` в тестах
- [ ] 2.2 Регенерировать все моки (`go generate ./...`), удалить старые сгенерированные файлы, `go mod tidy`

## 3. Health и оркестрация

- [ ] 3.1 `toolkit/pkg/httpx`: обработчики live/ready (JSON-тела по спеке); `toolkit/pkg/port/http`: регистрация `/health/live`, `/health/ready` до middleware, опция `WithReadinessCheck(func(ctx) error)`
- [ ] 3.2 `toolkit/pkg/port/nats`: метод `Ready() error` (статус соединения); `toolkit/pkg/port/grpc`: регистрация `grpc_health_v1` на сервере; `toolkit/pkg/auth/client`: `Ready(ctx)` через health-клиента
- [ ] 3.3 Wiring всех сервисов: readiness по зависимостям (auth — postgres; question — postgres, gRPC auth; reporting — NATS, gRPC auth; notificationhub — NATS)
- [ ] 3.4 `docker-compose.yml`: healthcheck контейнеров приложений по `/health/live`; сервис `postgres-migrate` (профили `services`, `l1`, `l2`), `depends_on` приложений; `dockerfile`: `HEALTHCHECK` не требуется (compose задаёт), базовый образ зафиксирован по версии, непривилегированный пользователь
- [ ] 3.5 Taskfile: `services:run`/`l1_test`/`l2_test` больше не вызывают `postgres:migrate:up` отдельно (миграции — сервис); задачи миграций остаются для локального запуска

## 4. Мёртвый код и переименования

- [ ] 4.1 Удалить: `question/internal/adapter/generator/unix_time`, `auth/pkg/dto.UserClaimsDTO`, `auth` `DefaultTopicLimit`, `question` `DefaultTopicTimeLimit`, `notificationhub` `HTTPFormat`, `question` `SessionFinishedEventType`, `notificationhub` `TitlePrefix`, ветку init-state в `StoreSession` (`makeInitStateSessionQuery`), `GetEventTimeout` в конфигах question/notificationhub и ключи `nats.event_timeout`/`nats.subject` (auth) из `deployment/*.yaml`
- [ ] 4.2 Переименовать идентификаторы: `CovertToFormat` → `ConvertToFormat`, `Proccess` → `Process`, `GetQueueimit` → `GetQueueLimit`, `forbidded` → `forbidden`, `qusetion` → `question`, `sesseionResult` → `sessionResult`, `buiseness` → `business`, `strarted` → `started`, `shudown` → `shutdown`, `anwer` → `answer`, `lentgh` → `length`, `avaliable` → `available`, `failire` → `failure`, `creaure` → `create`, `GetGetUserByID` → `GetUserByID` (сообщения логов)
- [ ] 4.3 Переименовать пакеты: `auth/internal/adapter/hasher/bcryption` → `hasher/bcrypt`; `auth/internal/adapter/generator/google` → `generator/uuid`; уведомить в сообщениях логов
- [ ] 4.4 `grep` по списку опечаток из 4.2–4.3 — пусто

## 5. Документация правил

- [ ] 5.1 `AGENTS.md`: удалить устаревшее «Known debt: uuid in dynamic_registration.go»; привести имена задач к фактическим (`task grpc:generate`, `task swag_gen`) либо добавить алиасы `proto`/`swagger` в taskfile и оставить ссылки; уточнить, что coverage-гейт появится в `harden-tests`
- [ ] 5.2 `readme.md`: версия Go (1.27), актуальный раздел «Тестирование» (L1/L2 запускаются с миграциями через compose), убрать недостоверные пункты из «Планы» или пометить как backlog
- [ ] 5.3 `CLAUDE.md`: убрать шаблонные заглушки (`_Add your build and test commands here_`), оставить ссылку на AGENTS.md и readme

## 6. Проверка

- [ ] 6.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [ ] 6.2 `task services:run`: все приложения healthy; `curl :8090/health/live` → 200; при остановленном postgres `curl :8090/health/ready` → 503 с `postgres` в `dependencies`
- [ ] 6.3 `task l1_test`, `task l2_test` — зелёные
