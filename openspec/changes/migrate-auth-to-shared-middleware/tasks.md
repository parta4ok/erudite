# Tasks: migrate-auth-to-shared-middleware

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. Отмечаются в ходе apply.
На момент утверждения change всё не начато. Задачи опираются на существующую инфраструктуру (middleware и `Route.Rights` уже реализованы в предыдущих задачах эпика) — помечено как «(уже есть)».

## 1. Toolkit: опция пропуска путей

- [ ] 1.1 В `toolkit/pkg/middleware/introspection.go` (сам middleware уже есть) добавить вариативную опцию `WithSkipPaths(paths ...string)` и обработку в `NewIntrospectMiddleware`: запрос по пропускаемому пути проходит без проверки заголовка и интроспекции
- [ ] 1.2 Юнит-тест middleware: путь в skip-списке → next вызван без токена; путь вне списка без токена → 401; с `ErrUnauthorized` от интроспектора → 401; прочая ошибка → 500; успех → claims в ctx
- [ ] 1.3 Создать в toolkit общий хелпер записи ошибки (JSON `{"status_code", "err_msg"}`, `Content-Type: application/json`) и перевести на него middleware и `requireRights` (в `pkg/port/http`); юнит-тест проверяет статус, тело и заголовок

## 2. Локальный Introspector в auth

- [ ] 2.1 Создать адаптер, реализующий `middleware.Introspector` (интерфейс уже есть в toolkit): `Introspect(ctx, token)` вызывает `factory.NewIntrospectedCommand(token).Exec(ctx)` (команда уже есть); ошибки `ErrInvalidJWT`/`ErrNotFound` → `middleware.ErrUnauthorized`, прочие → `entities.ErrInternal`; payload конвертируется в `*accessor.Claims`

## 3. Wiring и маршруты

- [ ] 3.1 В `auth/pkg/application/application.go` подключить `middleware.NewIntrospectMiddleware(localIntrospector, middleware.WithSkipPaths("/auth/v1/signin", "/auth/v1/dynamic-registration"))` к публичному HTTP-порту
- [ ] 3.2 В `Routes()` auth проставить права через существующее поле `Route.Rights` (механизм проверки уже есть в toolkit-порте): `add-user`, `delete-user`, `update-user`, `add-group`, `users`, `groups` → `[]string{right_admin}`; `/{user_id}/mentor-groups` → `[]string{right_mentor}`; `signin`, `dynamic-registration` — без прав
- [ ] 3.3 Удалить вызовы `getValidatedAuthContext` из всех хендлеров и сам метод (включая `checkUserRights`, если используется только им)

## 4. Маппинг ошибок

- [ ] 4.1 В `errProcessing` auth добавить ветку `errors.Is(err, middleware.ErrUnauthorized) → http.StatusUnauthorized`

## 5. Проверка

- [ ] 5.1 `go build ./... && go test ./...` — зелёные
- [ ] 5.2 `task l2_test` — зелёный (включая существующие 403-кейсы на auth-эндпоинтах)
- [ ] 5.3 Ручной чек-лист на стенде (`task services:run`): signin без токена → 201; `GET /auth/v1/users` с битым токеном → 401 (не 500); студент на `GET /auth/v1/users` → 403; `dynamic-registration` без токена → 200
