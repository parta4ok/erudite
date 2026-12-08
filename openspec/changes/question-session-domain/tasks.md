# Tasks: question-session-domain

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато. Зависит от `unify-contracts` (тип события, статус/оценка) и `refactor-foundation`.

## 1. Миграция хранилища

- [ ] 1.1 Миграция `sessions_single_row`: дедупликация строк по `session_id` (оставить последнюю по `updated_at`; удалить промежуточные `active` для завершённых), `UNIQUE (session_id)`, индексы `(user_id, state, updated_at)`, `(state, updated_at)`, `answers → JSONB`, `duration_limit → BIGINT`, колонки `status`, `score`, `completed_at`; down-миграция
- [ ] 1.2 Миграция `outbox_status`: `status`, `attempts`, `last_error` вместо `published`/`published_at`; индекс `(status)`; down-миграция
- [ ] 1.3 L1-тесты миграций на тестовой БД: дедупликация, уникальность, upsert

## 2. Домен

- [ ] 2.1 `entities.SessionSnapshot`, `entities.RestoreSession(snapshot, sessionStorage) (*Session, error)`; `WithNilState` и передача генератора при восстановлении удалены
- [ ] 2.2 `entities.SessionResult{Status, Score, ...}`; `CompletedSessionState.processingResult` возвращает статус/оценку; порог `pass_score` — опция `cases.WithPassScore` (конфиг `kvs.session.pass_score`, default 60), `DefaultBorderResult` удалён
- [ ] 2.3 Unit-тесты: восстановление всех трёх состояний, истечение, порог, `expired` → score 0

## 3. Репозитории и адаптер

- [ ] 3.1 Интерфейсы `cases.SessionRepository`, `cases.TopicRepository`, `cases.OutboxRepository`; `SessionStorage`/`EventStorage`/`Storage` удалены
- [ ] 3.2 Postgres-адаптер разделён на `session_repo.go`, `topic_repo.go`, `outbox_repo.go` (типы `SessionRepo`, `TopicRepo`, `OutboxRepo` над общим пулом); маппинг строк → `SessionSnapshot`; `recoverSession` и сборка состояний из адаптера удалены
- [ ] 3.3 `SessionRepo.Store` — upsert `ON CONFLICT (session_id) DO UPDATE`; `GetByID` — по ключу без `ORDER BY`; `ListCompleted(userID)`; `CountCompletedToday(ctx, userID) (int, error)` по D1
- [ ] 3.4 `SessionServiceBase`: лимит через `CountCompletedToday` (SQL прежнего `IsDailySessionLimitReached` удалён); `StoreSession` для `completed` пишет `status`, `score`, `completed_at` и событие в одной транзакции
- [ ] 3.5 `deployment/question.yaml`: `day_session_limit` 1 → 3 (default по design D1); l2-профиль — то же значение, отдельный ключ для `time_to_respond=1s` только в l2

## 4. Outbox

- [ ] 4.1 `cases.OutboxService.PublishPending(ctx)`: транзакция с `FOR UPDATE SKIP LOCKED`, публикация события внутри транзакции, собственный таймаут на событие (`nats.event_timeout`), `attempts`/`last_error`/`failed` после `max_attempts` (конфиг `kvs.outbox.max_attempts`, default 10)
- [ ] 4.2 `FlushPublished` перенесён в `OutboxService`; `pkg/application`: cron-задачи вызывают сервис, логика публикации из wiring удалена
- [ ] 4.3 L1-тесты: два конкурентных пулла не пересекаются (`SKIP LOCKED`), `failed` после `max_attempts`, rollback при ошибке публикации

## 5. Проверка

- [ ] 5.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [ ] 5.2 `task l1_test` — зелёный
- [ ] 5.3 L2: лимит по D1 (`day_session_limit = 3` в l2-профиле: три сессии → 201, четвёртая → 403; сессия по другой теме после исчерпания → 403; `expired` не считается — тест с `time_to_respond=1s`, `TestCompleteSessionWithExpiredTime` раскомментирован); `TestStudentCannotCreateSecondSessionAfterCompletingFirst` переписан под лимит 3; повторное завершение → 409 (из `unify-contracts`) и данные не меняются
