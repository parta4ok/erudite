# Tasks: unify-config-observability

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато. Зависит от `refactor-foundation`.

## 1. Загрузчик конфигурации

- [ ] 1.1 `toolkit/pkg/config`: `Load(path, service) (*viper.Viper, error)` с `AutomaticEnv`, префиксом `<SERVICE>`, заменой `.` → `_`; хелпер `Decode(v, &struct, knownKeys)` возвращающий агрегат ошибок по ключам
- [ ] 1.2 Типизированные структуры `auth.Config`, `question.Config`, `reporting.Config`, `notificationhub.Config` с `Validate()` и `knownKeys()`; секрет и DSN auth (`auth.jwt.secret`, `auth.storage.postgres.dsn`) — обязательные ключи, читаются из окружения (`AUTH_JWT_SECRET`, `AUTH_STORAGE_POSTGRES_DSN`), пустое значение — ошибка `Validate()` с именем ключа; старые `adapter/config.Config` с геттерами удалены; `BaseConfig` — интерфейс, реализуемый новыми структурами
- [ ] 1.3 Схема ключей по D2 во всех `deployment/*.yaml` (`kvs.*` → `question.*`, адреса полного вида, `storage.postgres.dsn`, `tracing.enabled`); в `deployment/auth.yaml` `jwt.secret` и `storage.postgres.dsn` — пустые заглушки, значения приходят из окружения; `auth_app` в `docker-compose.yml` получает `env_file: .env` (как `notificationhub_app`); в `.env.example` — `AUTH_JWT_SECRET`, `AUTH_STORAGE_POSTGRES_DSN` и переменные остальных сервисов; мёртвые ключи удалены; wiring без конкатенации портов

## 2. Проверка схемы

- [ ] 2.1 `deployment/config_test.go`: для каждого yaml — `Load`/`Decode`/`Validate`, неизвестные ключи — ошибка с именем; тест подставляет заглушки секрета и DSN через `t.Setenv`; тест идёт в unit-прогоне CI (без тегов)

## 3. Request-id

- [ ] 3.1 `toolkit/pkg/middleware`: `RequestID` (заголовок → контекст → ответ); `tracer.HTTPServerMiddleware` добавляет атрибут `request_id`
- [ ] 3.2 `toolkit/pkg/logger`: handler, добавляющий `request_id` из ctx; вызовы в HTTP/NATS-путях переведены на `*Context(ctx, …)`
- [ ] 3.3 `tracer.InjectNATS/ExtractNATS`: заголовок `X-Request-Id` переносится и извлекается в ctx consumer'а

## 4. Гигиена логов

- [ ] 4.1 `slog.Info("<Op> started|completed|finished")` → `slog.Debug` по всем сервисам и toolkit (список файлов — в PR)
- [ ] 4.2 Удалены дублирующие `slog.Error` в командах и адаптерах (оставлены `span.SetError` и `errors.Wrap`); единственный лог ошибки — в обработчике порта; `Warn` для `ErrNotFound` на GET
- [ ] 4.3 Проверка: успешный `GET /kvs/v1/topics` при `level=info` не оставляет записей в логе; при `level=debug` — записи с `request_id` в каждой записи

## 5. Проверка

- [ ] 5.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [ ] 5.2 Старт question без `question.http.public.addr` и с `time_to_respond: abc` — понятные ошибки; старт auth без секрета в окружении (`AUTH_JWT_SECRET`) — понятная ошибка; `QUESTION_SESSION_DAY_SESSION_LIMIT=3` переопределяет yaml
- [ ] 5.3 L2 зелёный; заголовок `X-Request-Id` присутствует в ответах всех сервисов
- [ ] 5.4 `git grep -l erudite_secret -- . ':!openspec'` — пусто (сценарий «Проверка репозитория»)
