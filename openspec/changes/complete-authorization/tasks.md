# Tasks: complete-authorization

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

## 1. Типизированные команды

- [ ] 1.1 `entities.Command[T]`: `Exec(ctx) (T, error)`; `CommandResult` удалён; каждая команда возвращает конкретный тип (`*Session` для signin с полем `Token`, `*User`, `[]*Group`, `string` для group title и т.д.)
- [ ] 1.2 `cases.CommandFactory` возвращает конкретные команды; мок `cases/testdata/command_factory.go` перегенерирован
- [ ] 1.3 Обработчики HTTP и gRPC, адаптер `introspector`: убрать `res.Success`/type assertion; ошибки → `httpx.Error` / статус-коды

## 2. Целостность данных

- [ ] 2.1 Миграция `unique_users`: `CREATE UNIQUE INDEX` на `auth.users (uid)` и `(name)`; up-миграция падает при существующих дубликатах (без авто-очистки); down удаляет индексы
- [ ] 2.2 `StoreUser`: удалён `SELECT ... FOR check`; `pgconn.PgError` `23505` → `ErrAlreadyExists`; `UpdateUser`: то же для `name`; `AddUserCommand`: удалён предварительный `GetUserByUsername`
- [ ] 2.3 L1-тесты: дубль `uid`/`name` → `ErrAlreadyExists`; дубль `name` при `UpdateUser` → `ErrAlreadyExists`

## 3. Валидация и guards

- [ ] 3.1 `toolkit/pkg/accessor`: `IsKnownRight(string) bool`, `KnownRights() []string`; depguard/AGENTS.md: `cases` может импортировать `toolkit/pkg/accessor`
- [ ] 3.2 `AddUserCommand`, `UpdateUserCommand`: неизвестное право → `ErrInvalidParam`; пароль < 8 символов → `ErrUnprocessibleEntity` (новая sentinel-ошибка в `entities`), при обновлении — только если пароль передан
- [ ] 3.3 `DeleteUserCommand`, `UpdateUserCommand`: guard последнего администратора (`ErrLastAdmin`, транзакция с `FOR UPDATE` на цели); storage: `CountUsersWithRight(ctx, right) (int, error)`, `RemoveUser`/`UpdateUser` — в транзакции с блокировкой строки
- [ ] 3.4 `AddGroupCommand`: `linked_id` существует и имеет `mentor`, иначе `ErrInvalidParam`; `AddUserCommand`/`UpdateUserCommand`: `group_id` существует, иначе `ErrNotFound`; FK violation в storage → `ErrNotFound`
- [ ] 3.5 `httpx`: `ErrLastAdmin` → 409, `ErrUnprocessibleEntity` → 422
- [ ] 3.6 Unit-тесты команд: каждое правило — негативный и позитивный кейс

## 4. Секреты

- [ ] 4.1 `auth/internal/adapter/config`: `AUTH_JWT_SECRET`, `AUTH_POSTGRES_CONNECTION` через `AutomaticEnv`; пустые → ошибка старта; `deployment/auth.yaml` без `jwt.secret` и `postgres.connection`
- [ ] 4.2 `.env.example` (новый, в `gitignore` остаётся `.env`): `AUTH_JWT_SECRET=`, `AUTH_POSTGRES_DSN=`, `MAIL_PASSWORD=`, `TG_BOT_TOKEN=`; compose передаёт переменные приложениям через `env_file`
- [ ] 4.3 taskfile-задачи локального запуска (`run_auth_local` и др.) документируют необходимые переменные
- [ ] 4.4 `jwt_provider.NewProvider`: пустой `aud` → ошибка старта `ErrInvalidParam` + unit-тест (закрывает study_platform-ckq)

## 5. Проверка

- [ ] 5.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [ ] 5.2 `task l1_test` (миграция накатывается на тестовую БД) — зелёный
- [ ] 5.3 L2: неизвестное право → 400; дубль имени → 409; удаление последнего admin → 409; несуществующая группа → 404; короткий пароль → 422; старт auth без `AUTH_JWT_SECRET` → ошибка
- [ ] 5.4 `git grep erudite_secret` — пусто
