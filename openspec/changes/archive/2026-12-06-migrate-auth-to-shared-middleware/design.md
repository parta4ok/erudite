# Design: migrate-auth-to-shared-middleware

## Context

В toolkit уже есть `middleware.NewIntrospectMiddleware(introspector)`, используемый question и reporting: парсинг Bearer, интроспекция через gRPC-клиент, claims в контекст, 401/500 по типу ошибки. В auth ситуация иная: интроспекция выполняется локально (свой JWT-провайдер + БД), gRPC-вызов не нужен; аутентификация размазана по хендлерам через `getValidatedAuthContext`.

## Goals / Non-Goals

- Goal: единый механизм аутентификации во всех трёх сервисах.
- Goal: публичные маршруты (`signin`, `dynamic-registration`) настраиваются декларативно.
- Goal: единообразное JSON-тело ошибок от всех компонентов (обработчики, middleware, проверка прав).
- Non-goal: унификация словаря прав (следующая задача эпика — oc5.4).
- Non-goal: сервисные `ErrorDTO` в `pkg/dto` не трогаем — они нужны для swagger-аннотаций; хелпер toolkit воспроизводит их JSON-форму.

## Decisions

### D1: Локальная реализация Introspector

Внутри auth создаётся адаптер, реализующий `middleware.Introspector`:

- `Introspect(ctx, token)` вызывает `factory.NewIntrospectedCommand(token).Exec(ctx)`;
- ошибки: `ErrInvalidJWT`/`ErrNotFound` → `middleware.ErrUnauthorized`, прочее → `entities.ErrInternal`;
- успех: `Payload.(*entities.UserClaims)` → `*accessor.Claims`.

Альтернатива — gRPC-вызов к самому себе — отклонена: лишний сетевой хоп без пользы.

### D2: Skip-пути как опция middleware

`NewIntrospectMiddleware` получает вариативную опцию `WithSkipPaths(paths ...string)`: запросы, чей путь совпадает с элементом списка, проходят без аутентификации. Сравнение — точное совпадение пути (без wildcard, потребности нет).

Альтернатива — обёртка только защищённых роутов — отклонена: текущий API порта применяет middleware глобально через `router.Use`, пер-route обёртки потребовали бы перестройки порта.

### D3: Права — через существующий Route.Rights

Механизм декларативных прав уже реализован (oc5.3 блок 1). В `Routes()` auth проставляются права, из хендлеров удаляются императивные проверки.

### D4: Маппинг ошибок в errProcessing

Добавляется ветка `middleware.ErrUnauthorized → 401`. Баг «битый токен → 500» исчезает, потому что локальный интроспектор (D1) мапит JWT-ошибки в `ErrUnauthorized`. Баг двойного `WriteHeader` исчезает вместе с удалением `getValidatedAuthContext` (второй вызов жил в нём).

### D5: Общий хелпер записи ошибки в toolkit

Middleware и `requireRights` сейчас пишут ошибки через `http.Error` (plain text), а обработчики — через сервисные `ErrorDTO` (JSON `{"status_code", "err_msg"}`). Toolkit не может импортировать сервисные DTO (обратное направление зависимостей). Решение: хелпер `WriteError(w, status, msg)` в toolkit, воспроизводящий JSON-форму `ErrorDTO` с `Content-Type: application/json`; middleware и `requireRights` переводятся на него. Сервисные `errProcessing` продолжают работать без изменений (форма совпадает); их перевод на общий хелпер — отдельная зачистка, вне этого change.

## Risks / Trade-offs

- **Пропущенный skip-путь ломает signin.** Митигация: L2-тест входа без токена уже существует (`TestSignin`-подобные сценарии), плюс ручная проверка по чек-листу задач.
- **Точное совпадение путей** в skip-списке не покроет будущие версии путей (`/auth/v2/...`) — приемлемо: список обновляется вместе с маршрутами, он в том же файле wiring.

## Migration Plan

Изменение обратно совместимо на уровне API: статусы 401/403 появляются там, где раньше были 500/403-через-баг. Порядок: toolkit-опция → адаптер → wiring → удаление старого механизма → проверка. Откат — реверс коммита, состояния данных изменение не касается.
