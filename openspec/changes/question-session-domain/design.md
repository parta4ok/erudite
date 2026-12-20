# Design: question-session-domain

## Context

Сессия — state machine (`Init/Active/CompletedSessionState`) над `Session`; состояние персистится побочно: `StoreSession` вставляет новую строку на каждое изменение, чтение берёт последнюю по `updated_at`. Восстановление состояния (`recoverSession`, `GetAllCompletedUserSessions`) — в Postgres-адаптере. Outbox-пулл — cron в `pkg/application`. Правило лимита в SQL: количество завершённых сессий сегодня с пересечением тем, сгруппированное по темам, максимум.

## Goals / Non-Goals

- Goal: ядро описано спекой и совпадает с кодом; домен восстанавливается из снимка, адаптер только мапит.
- Goal: outbox корректен при нескольких экземплярах и не крутит вечные повторы.
- Non-goal: CQRS/read-model для reporting (план README), истечение по таймеру, ограничение активных сессий.

## Decisions

### D1: Семантика дневного лимита — «N завершённых неистёкших сессий за сутки (UTC), независимо от тем» (подтверждено владельцем 2026-12-08; default `daily_session_limit = 3`)

Альтернативы: (a) текущее «по пересечению тем» — контринтуитивно и не документировано, SQL с группировкой и максимумом хрупок; (b) «N сессий в день по каждой теме» — сложнее объяснять и проверять. Выбрано простое правило; `expired` не считается, чтобы сбой по времени не сжигал попытку. SQL: `COUNT(*) WHERE user_id=$1 AND state='completed' AND status IN ('passed','failed') AND completed_at::date = CURRENT_DATE`.

Число — параметр развёртывания, в коде нет cap. Default 3 обосновано: сессия ≈ 20–30 мин (10 вопросов × 1 мин × 2–3 темы); при банке 30 вопросов на тему три сессии показывают ≈70 % банка, дальше прирост обучения мал; каждая сессия — уведомление ментору (группа 20 × 3 = до 60 в день), 5 и выше — режим «перед экзаменом», а не норма. Со старым правилом при limit=1 фактически допускались 3 сессии в день (по одной на тему), поэтому 3 сохраняет сегодняшнюю практическую норму. Менторы/admin не ограничены правом `unlimited_sessions`.

### D2: Одна строка на сессию, upsert по `session_id`

Миграция: дедупликация существующих строк (оставить последнюю по `updated_at` для каждого `session_id`), `UNIQUE (session_id)`, индексы `(user_id, state, updated_at)`, `(state, updated_at)`; `answers → JSONB`, `duration_limit → BIGINT`. `StoreSession` → `INSERT ... ON CONFLICT (session_id) DO UPDATE` с обновлением `state`, `answers`, `is_expired`, `status`, `score`, `updated_at`. Достоинство: чтение без `ORDER BY ... LIMIT 1`, целостность по ключу.

### D3: Восстановление — в домене

`entities.SessionSnapshot{ID, UserID, Topics, State, StartedAt, Duration, Questions, Answers, Expired}` и `entities.RestoreSession(snapshot, sessionStorage) (*Session, error)` строят нужное состояние. Адаптер возвращает снимок; генератор ID и `WithNilState` из пути восстановления исчезают (ID выдаётся только при создании).

### D4: Репозитории по агрегатам

Интерфейсы `cases.SessionRepository` (`Store`, `GetByID`, `ListCompleted`, `CountCompletedToday`), `cases.TopicRepository` (`List`, `GetQuestions`, `ListPassed`), `cases.OutboxRepository` (`GetUnpublished`, `MarkPublished`, `MarkFailed`, `Flush`). Один `postgres.Storage` может реализовывать все три, но в отдельных файлах и типах (`sessionRepo`, `topicRepo`, `outboxRepo`). `EventStorage`/`SessionStorage` интерфейсы объединяются в новые.

### D5: Outbox — состояние вместо флага

Колонки `status (`pending|published|failed`)`, `attempts`, `last_error` заменяют `published bool`. Пулл: `BEGIN; SELECT ... WHERE status='pending' FOR UPDATE SKIP LOCKED LIMIT n;` — публикация внутри транзакции, затем `UPDATE status='published'` и `COMMIT`; при ошибке — `attempts+1`, `last_error`, `status='failed'` при `attempts >= max_attempts`, `COMMIT`. At-least-once (коммит после публикации). Тик — `cases.OutboxService.PublishPending(ctx)`, таймаут на событие `nats.event_timeout` (ключ перестаёт быть мёртвым). `FlushPublishedEvents` переносится туда же.

### D6: Статус и оценка — в домене

`SessionResult{Status (passed|failed|expired), Score float64, ...}`; `DefaultBorderResult` → конфиг `kvs.session.pass_score` (60). Полезная нагрузка события — `events/v1.SessionCompleted` (зависит от `unify-contracts`).

## Risks / Trade-offs

- **Миграция дедуплицирует историю** — старые промежуточные строки `active` для завершённых сессий удаляются; `completed`-история сохраняется. Down-миграция восстанавливает структуру, но не удалённые дубли.
- **D1 меняет поведение для пользователей** — если текущее «по темам» было осознанным, спека правится до реализации.
- **At-least-once вместо exactly-once** — потребители (reporting) идемпотентны по `session_id`? Сегодня нет: повторное событие → повторный отчёт. Фиксируется в `reporting-notification-resilience` (дедуп по `session_id`).
