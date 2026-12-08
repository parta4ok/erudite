# Tasks: harden-tests

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато. Зависит от `reporting-notification-resilience`. Пороги coverage зафиксированы владельцем (design D1).

## 1. Порты и адаптеры

- [ ] 1.1 HTTP-обработчики auth (`httptest` + мок `cases.CommandFactory`): каждый маршрут — успех, 400/401/403/404/409/422 по спекам, envelope во всех ошибках
- [ ] 1.2 HTTP-обработчики question (public/private): успех, 401/403/404/409/422, пустые списки → 200
- [ ] 1.3 HTTP-обработчики reporting: 202, 403, 503 (очередь)
- [ ] 1.4 gRPC auth (`bufconn`): каждый RPC — OK и каждый статус-код по `auth-grpc-contract`
- [ ] 1.5 Адаптеры reporting (`auth_service`, `question_service`, `representer`) и notificationhub (`consumer`, `notifier/mail`, `notifier/telegram` через моки API): маппинг ошибок, рендер HTML, fallback цепочки
- [ ] 1.6 Toolkit: `port/http` (маршруты, права, health), `port/nats` (ack/nak по ошибке), `question/client` (`httptest`), `tracer` (request-id)

## 2. Недостающие слои

- [ ] 2.1 auth/entities: `Group`, `Student`, `DynamicUser`, `BaseEvent`, `DynamicRegistrationParameters`
- [ ] 2.2 reporting/entities: `PassedTopicsReport`, `SessionResult`, `BaseEvent`
- [ ] 2.3 notificationhub/entities и cases: `NormalEvent`, `User`, `MessageService`

## 3. Coverage-гейт

- [ ] 3.1 `tooling/coveragegate` (stdlib): разбор `coverage.out`, агрегат по слоям `*/internal/entities/`, `*/internal/cases/` и разбор по пакетам; `task test:cover` = `go test -coverprofile=coverage.out ./...` + гейт; CI публикует `coverage.out` и отчёт артефактом
- [ ] 3.2 Гейт по design D1: `entities`/`cases` ≥ 95 % агрегата по слою (exit 1 при нарушении), неблокирующий список пакетов слоя ниже 100 %; `ports`/`adapters` — без числового порога, только отчёт; unit-тест гейта на синтетическом профиле (порог пройден/провален, разбор по пакетам)

## 4. L2

- [ ] 4.1 Изоляция: каждый тест создаёт собственных пользователей/менторов/группы; общие админ-аккаунты только для `signin`; `t.Parallel` снят там, где есть общее состояние (лимиты, очередь отчётов)
- [ ] 4.2 Переименование по поведению: `TestCompleteSessionTwiceFailure` → `TestStudentDailyLimitAfterCompletedSession` и т.п.; `require` внутри горутин → передача ошибки в канал
- [ ] 4.3 Истечение: `time_to_respond=1s` в l2-профиле, `TestCompleteSessionWithExpiredTime` раскомментирован, sleep заменён на ожидание по времени с запасом
- [ ] 4.4 Ассерты отчётов: `passed-topics` → 202; sink-лог notificationhub содержит событие с `session_id` (проверка через `docker logs` или HTTP-заглушку sink)

## 5. Правила

- [ ] 5.1 `AGENTS.md` секция Testing: фактические пороги, обязательные слои, правило «новый код — с тестами по сценарию спеки»

## 6. Проверка

- [ ] 6.1 `go test ./... -race` зелёный; coverage-гейт проходит
- [ ] 6.2 `task l2_test` три раза подряд — без flakes; ни одной реальной отправки
