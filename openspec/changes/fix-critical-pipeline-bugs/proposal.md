# Proposal: fix-critical-pipeline-bugs

## Why

Аудит перед глобальным рефакторингом нашёл дефекты, которые роняют сервис или выдают штатную ситуацию за сбой, а также остаток IDOR в auth. Они не требуют redesign и закрываются до контрактных изменений (`unify-contracts`), чтобы конвейер «сессия → отчёт → уведомление» был стабилен, пока идёт остальная работа.

Дефекты reporting по коду:

- адаптер auth не смотрит `Error` в ответе: `GetUserByID` разыменовывает пустой `User` — паника; `GetGroupTitleByID` возвращает пустой результат как успех — `("", nil)`;
- воркер выполняет задачи без `recover` — паника задачи роняет процесс;
- «у студента нет ментора» выглядит сбоем хранилища: `NULL` в колонках ментора даёт `ErrInternal` и записи Error в auth и reporting.

Повторной доставки в reporting нет: сообщение подтверждается при постановке задачи в очередь. Поэтому потеря отчёта при ошибке задачи или при падении процесса после подтверждения — существующее поведение, оно выносится в `reporting-notification-resilience`.

## What Changes

- auth, хранилище: `GetLinkedUsers` для студента без ментора возвращает `Recipient: nil` вместо ошибки сканирования NULL; `GetMentorGroups` ментора без групп возвращает пустой список вместо `ErrNotFound`.
- auth, HTTP: `GET /auth/v1/{user_id}/mentor-groups` — субъект токена SHALL совпадать с `user_id` пути, иначе 403 (сейчас любой mentor читает группы чужого ментора).
- reporting: адаптеры auth-клиента не паникуют на ответе с пустым `User`/`Group` и `Error`; отсутствие получателя (студент без ментора, удалённый ментор) — терминальный исход: log + ack, без Nak и повторной доставки.
- reporting: воркер переживает панику задачи (recover + log), сервис не падает.
- tooling: CI `setup-environment` пишет `.env` без затирания `MAIL_PASSWORD`; NATS-мигратор завершается с кодом 1 при ошибке миграции. Спекой эти пункты не покрываются — это свойство сборки (прецедент: `harden-tests`, `skip_specs`); их трассировка — бриф `study_platform-kkk.1` (пункт 4) и этот proposal.

## Capabilities

### New Capabilities

- `report-delivery`: устойчивость доставки отчётов к отсутствию получателя и к панике в воркере (расширяется в `reporting-notification-resilience`).

### Modified Capabilities

- `auth-http-access`: владелец запроса групп ментора; пустой список вместо 404 для ментора без групп.

## Impact

- auth: `internal/entities/linked_users.go`, `internal/adapter/storage/postgres/storage.go`, `internal/port/grpc/private/server.go`, `internal/port/http/public/server.go`, L1-тесты хранилища
- reporting: `internal/adapter/auth_service/auth.go`, `internal/cases/reporting_service.go`
- контракты и документация: `api/http/v1/auth/swagger.json`, `taskfile.yml` (задача `swag_gen_auth`), `docs/auth/docs.md`
- `test/l2` (владелец и пустой список групп)
- tooling: `.github/actions/setup-environment/action.yml`, `toolkit/nats/migrations/cmd/main.go`
- Вне скоупа, осознанно: статус-коды gRPC и единый error envelope (`unify-contracts`), backoff/DLQ для потребителей (`reporting-notification-resilience`), UNIQUE-ограничения пользователей (`complete-authorization`)
