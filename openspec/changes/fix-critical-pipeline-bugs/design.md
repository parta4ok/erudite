# Design: fix-critical-pipeline-bugs

## Context

Конвейер отчётов: question публикует `sessions.result` в outbox → NATS → reporting → `GetLinkedUsers` (auth gRPC) → отчёт → NATS → notificationhub. Потребители настроены с `MaxDeliver = -1` и `Nak` без backoff: любая постоянная ошибка превращается в бесконечную повторную доставку. Найденные дефекты дают именно такие постоянные ошибки.

## Goals / Non-Goals

- Goal: ни один вход из пула (студент без ментора, удалённый ментор, ментор без групп, ответ auth с `Error`) не роняет сервис и не создаёт бесконечных повторов.
- Goal: закрыть IDOR в `mentor-groups` до пересмотра модели прав.
- Non-goal: менять контракт gRPC (статус-коды) — `unify-contracts`; backoff и DLQ — `reporting-notification-resilience`; роли admin/mentor — `complete-authorization`.

## Decisions

### D1: «Студент без ментора» — доменный факт, а не ошибка хранилища

`GetLinkedUsers` сканирует колонки ментора в допускающие NULL типы; если ментора нет — возвращает `LinkedUsers{Student, Recipient: nil}`. gRPC-хендлер передаёт `Recipient: nil` (proto допускает отсутствующее сообщение), контракт не меняется. Единственный потребитель — reporting.

### D2: Ownership mentor-groups — в обработчике, не в маршруте

`Route.Rights` имеет семантику «все права» — не выражает «mentor ИЛИ admin». Проверка `subject == user_id` выполняется в обработчике; право `mentor` остаётся на маршруте. Доступ admin к чужим группам — вопрос модели прав, вынесен в `complete-authorization`.

### D3: Терминальный исход по отсутствию получателя

Адаптер reporting мапит пустой `Recipient`/`User`/`Group` в `ErrNotFound`; `DeliverySessionResult` при `ErrNotFound` логирует warn и возвращает nil — потребитель ack'ает. Никакого сопоставления по строке `Error.message`: сигнал — пустое сообщение в ответе.

### D4: Recover в воркере — защитный, не основный

Корневые причины устранены D1/D3; recover оставляет сервис живым при будущих ошибках и логирует панику как ошибку.

### D5: Мигратор NATS завершается с кодом 1

`service_completed_successfully` в compose иначе маскирует провал миграции; приложение стартует без стримов и потребителей.

## Risks / Trade-offs

- **`Recipient: nil` на wire** — единственный потребитель учитывает nil; при появлении новых потребителей правило фиксируется в `auth-grpc-contract` (`unify-contracts`).
- **Бесконечные повторы остаются для других постоянных ошибок** (например, SMTP недоступен) — до `reporting-notification-resilience`; там вводятся backoff и терминальная обработка.
