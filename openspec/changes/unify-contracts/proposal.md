# Proposal: unify-contracts

## Why

Контракты разъехались: gRPC auth использует две модели ошибок одновременно (`Introspect` — статус-коды, остальные RPC — `Error{message}` с `nil`-ошибкой, поля в PascalCase); тела HTTP-ошибок различаются между middleware (`err_msg`) и обработчиками (`error_message`) в нарушение собственной спеки; сваггеры question перепутаны (публичный содержит приватный маршрут) и не пересобирались после удаления `{user_id}`; контракт событий продублирован в трёх пакетах без версии; полезная нагрузка отчёта ключируется текстом вопроса (коллизии, случайный порядок). Владелец проекта одобрил синхронные breaking-изменения HTTP с координацией фронтенда.

## What Changes

- gRPC `auth.proto`: ошибки всех RPC — через статус-коды (`InvalidArgument`, `NotFound`, `Unauthenticated`, `Internal`), сообщения `Error` удалены из ответов, поля в `snake_case`; клиенты (toolkit, question, reporting) мапят коды в sentinel-ошибки; drift-check `task grpc:generate` в CI.
- HTTP: единый error envelope `{"status_code","err_msg"}` через toolkit для обработчиков и middleware; коды: `POST /auth/v1/signin` → 200, `GET /reporting/v1/passed-topics` → 202, повторное завершение сессии → 409, неверная структура ответов → 422; поля `name` → `username`, `login` → `username`; `GET /auth/v1/mentor-groups` (субъект из токена, без `{user_id}`).
- Swagger: устранение перепутанных файлов, перегенерация, drift-check в CI (`task swag_gen` + `git diff --exit-code`).
- События: единый версионированный контракт `toolkit/pkg/events/v1` (`SessionCompleted`, `ReportReady`, `DynamicRegistrationStarted`); полезная нагрузка ключируется идентификаторами вопросов, оценка — числом со статус-enum; продюсеры и потребители переведены на контракт, дубли удалены.

## Capabilities

### New Capabilities

- `auth-grpc-contract`: контракт gRPC auth — статус-коды ошибок, именование, соответствие HTTP-семантике.
- `event-contract`: версионированный контракт событий NATS между сервисами.

### Modified Capabilities

- `auth-http-access`: error envelope, 200 на signin, путь `mentor-groups`, именование полей.
- `question-http-access`: error envelope, 409 на повторное завершение, 422.
- `reporting-http-access`: 202 вместо 200, error envelope.

## Impact

- `api/grpc/v1/auth.proto` + генераты, `api/http/v1/**/swagger.json`
- `toolkit/pkg/auth/client`, `toolkit/pkg/question/client`, новый `toolkit/pkg/events/v1`
- auth: gRPC-хендлер, HTTP-обработчики, DTO; question: обработчики, DTO, publisher, outbox payload; reporting: adapters, consumer, publisher; notificationhub: consumer
- Фронтенд (отдельный репозиторий): синхронное обновление под новый HTTP-контракт
- Спецификации и дизайн дополняются до начала реализации (planning boundary): требования выше — зафиксированный скоуп
