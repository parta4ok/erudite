# Proposal: rewrite-docs

## Why

Документация противоречит коду: `question/docs/*` описывает `uint64`-идентификаторы, пути `{user_id}`, Go 1.24.3, Kubernetes и `your-org/kvs`; `docs/auth/docs.md` и `notificationhub/docs` — классы и методы, которых нет (SMSNotifier, `GetUserByLogin`); `reporting/docs/case.md` устарел; `CLAUDE.md` содержит шаблонные заглушки; README описывает планы как актуальные. Спеки OpenSpec — единственный источник поведения — имеют `Purpose: TBD` и покрывают только HTTP-доступ. После программы рефакторинга (`session-lifecycle`, `outbox`, `report-delivery`, `notification-delivery`, `auth-grpc-contract`, `event-contract`, `user-management`, `service-*`) появилась основа для честной документации.

## What Changes

- Устаревшие `question/docs/*`, `docs/auth/docs.md`, `docs/question/docs.md`, `notificationhub/docs/*`, `reporting/docs/case.md` удаляются; вместо них — `docs/architecture.md` (слои, сервисы, контракты, потоки, где какие спеки) и `docs/adr/` (решения, уже зафиксированные в design.md изменений, кратко).
- README: актуальные возможности, контракты (ссылки на OpenSpec и `api/`), запуск (с `.env.example`), тестирование, без раздела «Планы» как обещаний.
- OpenSpec: `Purpose` заполнен для всех capabilities; справочник спеков (`openspec/specs/README.md`) — карта «capability → сервис → контракт».
- AGENTS.md — финальная сверка (ссылки на реальные задачи, правила импортов с `accessor`, testing-пороги).

## Capabilities

Изменений поведения нет: `skip_specs: true`.

## Impact

- Только документация: `readme.md`, `AGENTS.md`, `CLAUDE.md`, `docs/**`, `*/docs/**`, `openspec/specs/*/spec.md` (секция Purpose), `openspec/specs/README.md`
- Порядок: последний change программы — описывает уже реализованное
