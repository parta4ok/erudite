# Design: unify-contracts

## Context

Владелец одобрил синхронные breaking-изменения HTTP (фронт — отдельный репозиторий, обновляется в том же релизе). gRPC и события — внутренние, потребителей вне монорепозитория нет. Сваггеры и proto-генераты находятся в `api/` и должны пересобираться в CI.

## Goals / Non-Goals

- Goal: одна модель ошибок на транспорт (HTTP — envelope, gRPC — статус-коды), один контракт событий, идентифицируемая полезная нагрузка.
- Goal: дрейф генерируемых контрактов ловится CI, а не ревью.
- Non-goal: версияирование HTTP (`/v2`), обратная совместимость, схема `Error` для gRPC (удалена).

## Decisions

### D1: HTTP envelope и маппинг — в toolkit

`httpx.Error(w, err)`: одна таблица домен → статус (`ErrInvalidParam` → 400, `ErrUnprocessibleEntity` → 422, `ErrUnauthorized` → 401, `ErrForbidden` → 403, `ErrNotFound` → 404, `ErrAlreadyExists`/`ErrInvalidState` → 409, прочее → 500), тело `{"status_code","err_msg"}`. Сервисные `ErrorDTO` и `errProcessing` удаляются. Сообщение в теле — `err.Error()` без внутренних деталей БД (обрезка до первой строки обёртки).

### D2: gRPC — статус-коды, маппинг на клиенте

Таблица кодов в спеке `auth-grpc-contract`. `toolkit/pkg/auth/client` оборачивает каждый вызов: `status.Code(err)` → sentinel consumers (`ErrNotFound`, `ErrInvalidParam`, `ErrUnauthorized`, `ErrInternal`) через `errors.Wrap`. Сообщения `Error`, `LinkedID`, `MentorID`, `UserID`, `GroupID` удаляются; поля → `snake_case`. Генерация — `task grpc:generate`.

### D3: 202 для отчётов

Отчёт асинхронный по природе; 200 с пустым телом вводил в заблуждение. Переполнение очереди (`tasks` chan) → 503, чтобы клиент мог повторить.

### D4: `mentor-groups` по субъекту токена

Единый принцип ownership во всех сервисах: субъект из токена, путь не содержит идентификаторов владельца. Fast-track-проверка `user_id == subject` заменяется удалением параметра.

### D5: События

`toolkit/pkg/events/v1`: конверт с `version`, типы `SessionCompleted`, `ReportReady`, `DynamicRegistrationStarted`. Вопросы и ответы — списки с `question_id` (порядок сохраняется); `score float64`, `status` enum — доменная оценка без презентационных строк. HTML-рендеринг строит порядок по списку, а не по map. Субъекты NATS не меняются (`sessions.result`, `report.<kind>`, `report.short_password` → тип `DynamicRegistrationStarted`), поэтому миграции стримов не нужны.

### D6: Drift-check в CI

Job `contracts`: `task grpc:generate && task swag_gen && git diff --exit-code -- api/`. Генераты используются и docker-сборкой, поэтому проверка идёт до `build-services`.

### D7: Именование DTO

`username` везде; `fullname` остаётся (нет неоднозначности); `students_ids` → `student_ids`. Signin → 200 (ресурс не создаётся).

## Risks / Trade-offs

- **Фронт**: синхронный релиз; до его готовности main несовместим со старым фронтом — принято владельцем.
- **Удаление `Error` из proto** — бинарно несовместимо для клиентов; потребители только в монорепозитории, обновляются тем же change.
- **`score` вместо строки `grade`** — reporting/notificationhub рендерят процент на своей стороне; строка `"session expired"` заменяется на `status`.
