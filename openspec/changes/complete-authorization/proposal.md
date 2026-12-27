# Proposal: complete-authorization

## Why

Модель прав осталась строковой без ограничений: администратор может назначить любое неизвестное право, снять с себя `admin` или удалить себя (и последнего администратора), создать группу с несуществующим ментором или занятым названием; в `auth.users` нет UNIQUE-ограничений на `uid` и `name`, а проверка «существует ли пользователь» перед вставкой race-условна; парольной политики нет. Команды возвращают нетипизированный результат, поэтому обработчики разворачивают его и оберегаются от `nil` (баг `study_platform-9qt`).

## What Changes

Change делится на три PR (`SPLIT-PLAN.md`); порядок — A → B1 → B2. Спека утверждена владельцем опросом 2026-12-27 (`design.md`, раздел «Решения владельца»).

- **PR A — типизированные результаты команд** (видимое поведение не меняется): `Command[T]` с `Exec(ctx) (T, error)` вместо `CommandResult{Success, Message, Payload any}`; `T` — тип значения, которое команда отдаёт сегодня, новых типов нет; обработчики HTTP и gRPC без развёртки результата и проверок `res == nil`. `signin` при неизвестном пользователе выполняет то же сравнение пароля, что при неверном, — отказ не различается по времени.
- **PR B1 — целостность данных** (меняется только HTTP; gRPC — без изменений):
  - Миграции: `UNIQUE (uid)`, `UNIQUE (name)` для `auth.users`; избыточный `uid_idx` удаляется отдельной миграцией; конфликт вставки и обновления → 409; проверка перед вставкой и её транзакция удалены.
  - Несуществующий `group_id` у пользователя → 404 вместо 500 — только через ограничение БД.
  - `add-group` с занятым `title` → 409 вместо 500 (баг `study_platform-50a.31`).
- **PR B2 — валидация и guards** (меняется только HTTP; gRPC — без изменений):
  - Валидация прав по словарю toolkit при создании и обновлении пользователя: неизвестное имя → 400.
  - Защита последнего администратора: нельзя удалить единственного администратора и обновлением убрать у него `admin` → 409.
  - `add-group` с несуществующим `mentor_id` → 404, с ментором без права `mentor` → 422.
  - Парольная политика: минимум 8 символов при создании и при передаче в обновлении → 422; пустой пароль при создании — 400, как сегодня.

Не входит: единая схема конфигурации и чтение секрета и DSN из окружения — kkk.7 (`unify-config-observability`; секреты перенесены решением владельца 2026-12-27); динамическая регистрация — остаётся как есть (решение владельца 2026-12-08, долг зафиксирован в bd отдельно); роли как сущность, RBAC/ABAC, refresh-токены.

## Capabilities

### New Capabilities

- `user-management`: правила создания, изменения и удаления пользователей и групп — валидация прав, уникальность пользователя и группы, защита последнего администратора, ссылочная целостность, парольная политика.

### Modified Capabilities

- `auth-http-access`: требование «Отказ signin» дополняется — при неизвестном пользователе выполняется то же сравнение пароля, что при неверном.

## Impact

- **PR A:** `auth/internal/entities` (`Command[T]`, мок), `auth/internal/cases` (фабрика, `SignInCommand`, моки и их тесты), `auth/internal/port/http/public`, `auth/internal/port/grpc/private`, `auth/internal/adapter/introspector` и их тесты; `auth/pkg/application` — сигнатуры сборки. Вместе уходит правка артефактов `unify-config-observability` — перенос секретов (D7 в `design.md`).
- **PR B1:** `auth/deploy/migrations/postgres` (две миграции up и down), `auth/internal/adapter/storage/postgres` и его L1, `auth/internal/cases/common/storage.go` и мок, `auth/internal/cases/command/add_user_command.go`, `auth/internal/port/http/public` (аннотации сваггера), `api/http/v1/auth/swagger.json`, `test/l2/auth_l2_test.go`.
- **PR B2:** `auth/internal/cases/command/*` (валидация, guards), `auth/internal/cases/common/storage.go` и мок, `auth/internal/entities` (`ErrInvalidState`, `ErrUnprocessableEntity`, `MinPasswordLength`), `auth/internal/adapter/storage/postgres` и его L1, `auth/internal/port/http/public` (`statusMap`, аннотации сваггера), `api/http/v1/auth/swagger.json`, `test/l2/auth_l2_test.go`, `auth/pkg/application` (словарь прав), `readme.md`, `docs/adr/http-error-responses.md`.
- **Связанные задачи:** `kkk.7` `unify-config-observability` — принимает чтение секрета и DSN auth из окружения и требование «Секреты из окружения» (решение владельца 2026-12-27), зависимость `kkk.7 → kkk.4` снимается; баг `study_platform-50a.31` закрывается PR B1.
- **Миграция и выкатка.** Миграции катятся до кода PR B1; при дублях up падает с их числом, на долгоживущих данных до миграции проверяются два счётчика, упавшая снимается `migrate force`. Простоя нет — при построении индексов таблица пользователей кратко блокируется; откат — код и миграции вместе. Секреты не выкатываются: значение-заглушка остаётся до kkk.7 (D7).
- Новых зависимостей нет; gRPC-контракт (`auth-grpc-contract`) не меняется.
