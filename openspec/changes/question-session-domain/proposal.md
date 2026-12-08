# Proposal: question-session-domain

## Why

Ядро question не описано спекой: жизненный цикл сессии, правило дневного лимита (в коде — «по пересечению тем», в README — «дневной лимит»), истечение времени (проверяется только в момент завершения; L2-тест на это пропущен) живут только в коде. Восстановление сессии из БД — доменная логика — реализовано внутри Postgres-адаптера (God-class на три интерфейса, импортирует генератор ID и DTO). Таблица `kvs.sessions` без ключа и индексов: каждая запись состояния — новый INSERT, чтение — seq scan с `ORDER BY updated_at DESC LIMIT 1`; `duration_limit BIGSERIAL`, `answers JSON`. Outbox: `FOR UPDATE SKIP LOCKED` вне транзакции не работает, общий таймаут на батч, нет ограничения попыток — «вечный» фон для неподдерживаемого события.

## What Changes

- Спека `session-lifecycle`: состояния и переходы, владение, длительность и истечение, семантика дневного лимита (решение владельца фиксируется в design), повторные прохождения.
- Хранилище: миграция — `UNIQUE (session_id)`, индексы `(user_id, state, updated_at)`, `(state)`, `answers JSONB`, `duration_limit BIGINT`; запись состояния — upsert по `session_id` вместо вставки новой строки.
- Восстановление сессии переносится в домен: `entities.RestoreSession(SessionSnapshot)`; адаптер только мапит строки в снимок; `Storage` делится на `SessionRepository`, `TopicRepository`, `OutboxRepository` (отдельные файлы/типы).
- Outbox: чтение пулла в транзакции с `FOR UPDATE SKIP LOCKED`, колонки `attempts`, `last_error`, состояние `failed` после N попыток; собственный таймаут на событие; `publishEvents` переносится из `pkg/application` в `cases`.
- Оценка результата — числом и статус-enum (зависит от `unify-contracts`).

## Capabilities

### New Capabilities

- `session-lifecycle`: поведение сессии тестирования от создания до результата.
- `outbox`: надёжная публикация событий через транзакционный outbox.

### Modified Capabilities

- `question-http-access`: семантика дневного лимита и повторные сессии.

## Impact

- question: `internal/entities` (RestoreSession, snapshot), `internal/cases` (репозитории, outbox service), `internal/adapter/storage/postgres` (разделение, миграция маппинга), `pkg/application` (wiring, cron → cases)
- `question/deploy/migrations/postgres`: новая миграция (up/down)
- Спека и дизайн дополняются до начала реализации: семантика лимита и default 3 подтверждены владельцем (2026-12-08, design D1)
