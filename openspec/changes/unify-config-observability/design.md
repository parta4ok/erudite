# Design: unify-config-observability

## Context

`config.Config` в каждом сервисе — обёртка viper с геттерами; `BaseConfig` в toolkit — интерфейс из 8 методов, который каждая копия реализует через делегирование. Адреса: question/reporting/notificationhub — `:8080` в yaml; auth — `8091` + `":" +` в wiring. Логи — глобальный `slog`, `logger.InitConfiguredLogger` ставит default один раз.

## Goals / Non-Goals

- Goal: одна реализация загрузки; ошибка конфигурации видна на старте с именем ключа.
- Goal: запрос прослеживается по `request_id` в логах и трейсах; логи не шумят.
- Non-goal: метрики (вне скоупа по решению владельца), структурированные поля для каждой операции, изменение формата JSON.

## Decisions

### D1: Загрузчик + типизированные структуры + `validate`-теги

`toolkit/pkg/config.Load(path, service string) (*viper.Viper, error)`: читает yaml, `SetEnvPrefix(strings.ToUpper(service))`, `AutomaticEnv`, `SetEnvKeyReplacer(".", "_")`. Каждый сервис описывает структуру с тегами `mapstructure` и методом `Validate() error`, возвращающим агрегат ошибок (`key: reason`). `Unmarshal` + `Validate` — в `main`; ошибка → выход до wiring. Обязательные ключи — без default; опциональные — `default` в комментарии схемы и в `Validate` (нулевое значение → default, объявленный явно).

### D2: Схема ключей

`<service>.http.public.addr`, `<service>.http.private.addr` (question), `<service>.grpc.private.addr` (auth), `<service>.storage.postgres.dsn`, `<service>.nats.url`, `<service>.nats.*` (subject/timeout по сервису), `<service>.tracing.enabled`, `<service>.tracing.endpoint`, `<service>.shutdown_timeout`. `kvs.*` → `question.*`. Мёртвые ключи удаляются. Секреты auth читаются из окружения здесь (`auth.jwt.secret`, `auth.storage.postgres.dsn` → `AUTH_JWT_SECRET`, `AUTH_STORAGE_POSTGRES_DSN`; в yaml — заглушки) — перенесены из `complete-authorization` решением владельца 2026-12-27.

### D3: Проверка схемы

Тест в новом пакете `deployment` (только `_test.go`): для каждого yaml выполняет `Load` + `Unmarshal` + `Validate`; неизвестные ключи — ошибка. Список известных ключей задаётся явно в каждом сервисе (`knownKeys()` рядом со структурой конфигурации) и сверяется с `viper.AllKeys()`; без новых зависимостей.

### D4: Request-id в toolkit

`middleware.RequestID(next)`: читает `X-Request-Id`, иначе `uuid`; кладёт в контекст (`requestid.Key`), заголовок ответа, атрибут span (`tracer.HTTPServerMiddleware` читает из контекста). Логгер: `slog.Default().With("request_id", ...)` недоступен глобально — обработчики и команды продолжают использовать `slog`, поэтому request-id добавляется через кастомный `slog.Handler`, который достаёт значение из контекста (`handler.Handle(ctx, r)` получает ctx с 1.21 при `log/slog` через `slog.InfoContext`). Решение: в проекте вызовы `slog.Info(...)` без ctx заменяются на `InfoContext(ctx, ...)` в HTTP/NATS-путях; handler добавляет `request_id` при наличии в ctx. NATS: `InjectNATS` уже переносит trace-заголовки; request-id кладётся в `Nats-Msg-Id`? Нет — отдельный заголовок `X-Request-Id`, consumer извлекает в ctx.

### D5: Уровни и гигиена

Механическая замена: `slog.Info("<Op> started|completed")` → `slog.Debug`; `slog.Error` в командах/адаптерах → удалён (оставлены `span.SetError` и wrap), лог — в обработчике порта (HTTP/gRPC) и в NATS-порту (D1 resilience). Предупреждения (`Warn`) — для `ErrNotFound` на GET-запросах.

## Risks / Trade-offs

- **Большой механический дифф по логам** — риск потерять полезные сообщения; митигация — ревью по списку удалённых сообщений в tasks.
- **`InfoContext` вместо `slog.Info`** — затрагивает почти все файлы; альтернатива (глобальный logger с request-id) невозможна без ctx в Go. Принято.
- **Проверка схемы — ручной список известных ключей** — дублирует структуру; приемлемо, пока схема маленькая.
