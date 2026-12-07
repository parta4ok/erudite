# Proposal: enforce-ownership

## Why

Студенческие эндпоинты question принимают идентификатор пользователя из пути и никогда не сверяют его с субъектом токена: любой аутентифицированный пользователь может создать сессию или просмотреть результаты другого, зная его `user_id` (IDOR). `CompleteSession` не проверяет принадлежность сессии — чужую сессию можно завершить по `session_id`. reporting принимает `mentor_id` из пути — отчёты ментора доступные любому обладателю права `get_report`. Токен уже несёт достоверный субъект — доверять путь, а не claims, концептуально неверно.

## What Changes

- **BREAKING** (API): `user_id` удаляется из путей question — субъект берётся из токена: `POST /kvs/v1/start_session`, `POST /kvs/v1/{session_id}/complete_session`, `GET /kvs/v1/completed_sessions`.
- Проверка принадлежности сессии: завершить сессию может только её владелец (иначе 403).
- **BREAKING** (API): `mentor_id` удаляется из пути reporting — `GET /reporting/v1/passed-topics`, ментор из токена.
- Toolkit: хелпер извлечения субъекта из контекста.
- OpenAPI-спецификации question и reporting перегенерируются.

## Capabilities

### New Capabilities

- `reporting-http-access`: доступ к публичному HTTP-API reporting — отчёты ментора по субъекту токена.

### Modified Capabilities

- `question-http-access`: пути базовых эндпоинтов без `user_id`, субъект из токена; новое требование принадлежности сессии.

## Impact

- `question/internal/port/http/public/server.go` (пути, subjects), `question/internal/cases` (CompleteSession + ownership), `question/internal/port/http/public/service.go` (интерфейс);
- `reporting/internal/port/http/public/server.go`;
- `toolkit/pkg/accessor` — хелпер;
- `api/http/v1/**/swagger.json` — регенерация;
- L2-тесты: обновление URL, негативные ownership-кейсы.

## Coordination

Breaking change для фронтенда (отдельный репозиторий) — предупреждён, синхронная правка URL.
