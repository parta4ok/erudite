# Proposal: unify-contracts

## Why

Контракты разъехались. gRPC auth использует две модели ошибок одновременно: `Introspect` отвечает статус-кодами, остальные RPC — полезной нагрузкой `Error{message}` с `nil`-ошибкой, поля в PascalCase. Тела HTTP-ошибок различаются внутри одного ответа: middleware пишут `err_msg`, обработчики — `error_message`; коды не соответствуют смыслу (signin — 201, повторное завершение сессии — 500, отчёт ставится в очередь с 200, неверный пароль — 500). Спецификации OpenAPI не пересобирались после смены путей и обещают коды, которых нет в коде. Контракт событий живёт в одном общем DTO без версии при четырёх мёртвых копиях, полезная нагрузка отчёта ключируется текстом вопроса (коллизии, случайный порядок), субъект отчёта содержит ФИО студента (`report.session_result_<ФИО>`). Владелец проекта одобрил синхронные breaking-изменения HTTP с координацией фронтенда.

## What Changes

- gRPC `auth.proto`: ошибки всех RPC — через статус-коды (`InvalidArgument`, `NotFound`, `Unauthenticated`, `Internal`); из ответов удаляется сообщение `Error`, поля ответов — в `snake_case`, сообщения-запросы переименовываются в `<Rpc>Request`. Маппинг кодов в sentinel-ошибки делает клиент toolkit (`toolkit/pkg/auth/client`); адаптеры question и reporting перестают разбирать `Error.message`. Генераты проверяются drift-check'ом в CI.
- HTTP (**BREAKING**): единый error envelope `{"status_code","err_msg"}` через toolkit для обработчиков и middleware. Коды: `POST /auth/v1/signin` → 200 и единый код отказа при неверных учётных данных, повторное завершение сессии → 409, неверная структура ответов и тема без вопросов → 422, `GET /reporting/v1/passed-topics` → 202 либо 503 при переполнении очереди отчётов. Поля `name`/`login` → `username`, включая `students[].name` в ответах групп; `linked_id` → `mentor_id`; `GET /auth/v1/mentor-groups` (субъект из токена, без `{user_id}`).
- Swagger: аннотации приводятся к реальным путям, кодам и телу envelope (тип из toolkit); перегенерация; drift-check в CI (`task swag_gen` без диффа).
- События: единый версионированный контракт `toolkit/pkg/events/v1` (`SessionCompleted`, `ReportReady`, `DynamicRegistrationStarted`); полезная нагрузка ключируется идентификаторами вопросов, оценка — числом со статус-enum; субъект отчёта по сессии — `report.session_result`; продюсеры и потребители переведены на контракт, мёртвые копии удалены.

## Capabilities

### New Capabilities

- `auth-grpc-contract`: контракт gRPC auth — статус-коды ошибок, именование, соответствие HTTP-семантике.
- `event-contract`: версионированный контракт событий NATS между сервисами.

### Modified Capabilities

- `auth-http-access`: error envelope, 200 на signin и код отказа, путь `mentor-groups`, объём именования полей, ответы роутера на неизвестный путь.
- `question-http-access`: error envelope, 409 на повторное завершение, 422, ключ `student_ids` во внутреннем запросе пройденных тем.
- `reporting-http-access`: 202 вместо 200, 503 при переполнении очереди, error envelope.
- `report-delivery`: ответ auth без данных выражается статус-кодом gRPC, а не сообщением `Error`.

## Impact

- Контракты: `api/grpc/v1/auth.proto` + генераты, `api/http/v1/**/swagger.json`, `openspec/specs/report-delivery` (дельта).
- Toolkit: `toolkit/pkg/httpx`, `toolkit/pkg/auth/client`, `toolkit/pkg/port/http`, `toolkit/pkg/question/client`, новый `toolkit/pkg/events/v1`; удаление `toolkit/pkg/broker/nats/dto.go`.
- auth: gRPC-хендлер, HTTP-обработчики, команда signin, DTO, publisher.
- question: обработчики (public, private), `CreateSession`, `SessionResult` домена, storage (payload outbox), DTO.
- reporting: HTTP-обработчики, очередь задач, адаптер `auth_service`, consumer, publisher, HTML-рендеринг, DTO.
- notificationhub: consumer, `NormalEvent`, нотификаторы; удаление `notificationhub/pkg/dto/event_dto.go`.
- Tooling: `taskfile.yml` (область разбора swag), `.github/workflows/ci.yml` (job `contracts`), `test/ci` (ограничители нового job), `question/internal/port/http/tests` (контракт сваггеров).
- Документация: `AGENTS.md`, `docs/auth/docs.md`, `question/docs/API.md`, `docs/question/docs.md`, `question/docs/DEVELOPMENT.md`, `question/docs/DEPLOYMENT.md`, `question/docs/swagger.json`, `auth/docs/swagger.json` (устаревшие копии — удалить), `docs/adr/service-health.md`; новые ADR — по решениям дизайна.
- Внешнее: установка генераторов в CI с закреплёнными версиями (`protoc` — архив с GitHub Releases).
- Фронтенд (отдельный репозиторий): синхронное обновление под новый HTTP-контракт; состав изменений — раздел «Контрактный диф для фронтенда» в `design.md`.

## Поставка

Change поставлен четырьмя частями (`SPLIT-PLAN.md`), у каждой — своя ветка и свой PR:

- Часть 1 — PR #116/#117 (`unify-http-errors`).
- Часть 2 — PR #118/#119 (`unify-auth-grpc`).
- Часть 3 — PR #120/#121 (`unify-events`).
- Часть 4 — этот PR: job `contracts` в CI, задача `contracts:check`, ADR drift-check, удаление устаревших копий документации.

В `tasks.md` отмечены только задачи, закрытые этим PR: 7.3, 8.3, 8.7 (8.2 — частично: устаревшие копии удалены, ссылка поправлена); задачи остальных частей закрывались в изменениях частей и здесь отметок не получили. Дельты спек перенесены в основные спеки изменениями частей; сводный change дельты не переносит. Пункт D9 о словаре ошибок `toolkit/pkg/apperr` (сквозное исключение правила импортов) заменён решением владельца: словарь ошибок остаётся в сервисах (`openspec/changes/archive/2026-12-24-unify-http-errors/design.md`).
