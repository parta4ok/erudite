# Proposal: harden-tests

## Why

AGENTS.md заявляет «100% logic coverage для entities/cases», фактически: auth/entities 10 %, reporting/entities 0 %, reporting/cases 48 %, auth/cases/command 67 %, notificationhub 0 %; ни одного теста HTTP-портов, gRPC-хендлера и адаптеров (кроме storage). L2: пропущенный тест истечения, `TestCompleteSessionTwiceFailure` проверяет дневной лимит, `t.Parallel()` на общем состоянии, `require` внутри горутин, отчёты и уведомления не ассертятся. Coverage-гейта в CI нет — деградация невидима.

## What Changes

- Unit-тесты портов и адаптеров: HTTP-обработчики через `httptest` (все маршруты, коды, envelope), gRPC auth через `bufconn`, адаптеры reporting/notificationhub (моки клиентов).
- Coverage-гейт в CI по слоям: `entities`/`cases` — жёсткий порог ≥ 95 % агрегата с целью 100 % (неблокирующий разбор по пакетам); `ports`/`adapters` — без числового порога, требование «happy path + основные corner cases» проверяется ревью; отчёт `go test -coverprofile` в артефактах (design D1–D2).
- L2: изолированные пользователи на тест (без общих админ-сессий), снят `t.Parallel` с тестов, зависящих от общего состояния, переименованы тесты по поведению, `require` вынесены из горутин, добавлены ассерты reporting (202 + sink-лог) и notificationhub.
- Тест истечения сессии раскомментирован: l2-профиль задаёт `question.session.time_to_respond=1s`.
- Зависимость: `reporting-notification-resilience` (sink-режим, удаление персональных контактов).

## Capabilities

Изменений поведения нет: `skip_specs: true`. Спецификации не требуются — это тестовая инфраструктура и CI.

## Impact

- `*_test.go` во всех сервисах, новый `testdata` для gRPC
- `.github/workflows/ci.yml` (coverage-гейт, артефакты), `taskfile.yml` (`test:cover`)
- `test/l2/*`, `docker-compose.yml` (профиль l2)
- `AGENTS.md`: секция Testing приводится к фактическим правилам и порогам
