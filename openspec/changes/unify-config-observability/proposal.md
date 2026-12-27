# Proposal: unify-config-observability

## Why

Каждый сервис содержит собственную копию viper-обёртки (`config.Config`) с ~90 % одинакового кода; пространства ключей разные (`kvs.*` для question при имени сервиса question, `auth.*`, `reporting.*`, `notificationhub.*`), адрес порта задается то как `:8090`, то как `8091` с конкатенацией в wiring, мёртвые ключи (`nats.subject` в auth, `auth_service.address` в notificationhub), невалидный формат таймаута молча подставляет default. Логи: по два `slog.Info("X started/completed")` на каждый вызов, ошибки логируются и в команде, и в обработчике; нет request-id; `slog` глобальный.

## What Changes

- `toolkit/pkg/config`: загрузчик конфигурации (viper + `AutomaticEnv` с префиксом сервиса) и типизированные структуры с валидацией при старте — отсутствующий или невалидный ключ завершает запуск с указанием ключа; молчаливые fallback'ы удалены.
- Секреты auth читаются из окружения здесь — перенесены из `complete-authorization` решением владельца 2026-12-27: JWT-секрет и DSN приходят из `AUTH_JWT_SECRET`, `AUTH_STORAGE_POSTGRES_DSN`, в `deployment/auth.yaml` — заглушки; без значения сервис не стартует.
- Единая схема ключей `<service>.http.public.addr`, `<service>.storage.postgres.dsn`, `<service>.nats.url`, `<service>.tracing.*`, `<service>.shutdown_timeout`; адрес — полная строка `host:port`; мёртвые ключи удалены; `deployment/*.yaml` приведены к схеме.
- Observability: middleware request-id (`X-Request-Id`, генерируется при отсутствии, echoed в ответ, попадает в контекст и атрибуты span); логи «started/completed» → `Debug`; ошибка логируется один раз на границе (обработчик/порты), команды только оборачивают.

## Capabilities

### New Capabilities

- `service-configuration`: загрузка и валидация конфигурации сервисов; секреты auth из окружения.
- `service-observability`: идентификация запросов и уровни логирования.

## Impact

- `toolkit/pkg/config`, `toolkit/pkg/logger`, `toolkit/pkg/port/http`, `toolkit/pkg/tracer`
- конфиг-адаптеры всех сервисов → заменяются типизированными структурами; wiring всех сервисов
- `deployment/*.yaml`, `docker-compose.yml`, taskfile
- Все команды/обработчики: удаление дублирующего логирования (механический дифф)
- Спека и дизайн дополняются до начала реализации
