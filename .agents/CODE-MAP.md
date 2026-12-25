# Карта кода

Вход инженера: куда смотреть, не обходя репозиторий. Инженер дополняет карту при добавлении или переносе пакетов — в том же PR.

## Сервисы (гексагональная архитектура, общая у всех)

- `auth`, `question`, `reporting`, `notificationhub`
- Обработчики: `<svc>/internal/port/` — `http/public`, `http/private` (question), `http/httperr` (question — таблица «ошибка → код» сервиса), `nats` (reporting, notificationhub), `grpc/private` (auth); health — `toolkit/pkg/port/health`, wiring — `<svc>/pkg/application`
- Сценарии и сущности: `<svc>/internal/cases/` (auth: `command`, `common`), `<svc>/internal/entities/`
- Адаптеры: `<svc>/internal/adapter/` — `storage/postgres`, `message_broker/nats`, `config`; далее по сервисам: auth — `generator/uuid`, `hasher/bcrypt`, `jwt_provider`, `introspector`; question — `generator/crypto_processing`, `introspector/auth_service`; reporting — `auth_service`, `question_service`, `representer`; notificationhub — `notifier/mail`, `notifier/telegram`
- DTO: `<svc>/pkg/dto` (auth, question); миграции: `<svc>/deploy/migrations/postgres` (кроме notificationhub); сервисные docs: `<svc>/docs/`

## Общие пакеты

- `toolkit/pkg/`: `accessor`, `application`, `auth` (+`client`), `broker/nats` (`publisher`, `connopt`), `config`, `cron`, `events` (+`v1`), `httpx`, `logger`, `middleware`, `question` (+`client`), `testlogs` (тестовый перехват slog), `tracer`
- `toolkit/pkg/port/`: `grpc`, `http` (+`swaggerassert` — общий помощник контрактных тестов «спецификация = Routes()»), `nats`, `health`

## Контракты

- gRPC: `api/grpc/v1/` (auth); HTTP: `api/http/v1/<svc>/<public|private>/swagger.json`; события NATS: `toolkit/pkg/events/v1`
- Генерация: `task contracts:tools` ставит генераторы с закреплёнными версиями; `task grpc:generate`, `task swag_gen`; `task contracts:check` — перегенерация и проверка дрейфа `api/` (в CI — job `contracts`)

## Тесты

- Unit и изолированные — рядом с кодом: `<pkg>/*_test.go`, `testdata/`
- L1 (инфраструктурные адаптеры): build-тег `KVS_TEST_L1`, прогон `task l1_test`
- L2 (интеграционные, поднятые сервисы): `test/l2/` (auth, health, question), build-тег `KVS_TEST_L2`, прогон в CI
- CI-окружение: `test/ci/`
