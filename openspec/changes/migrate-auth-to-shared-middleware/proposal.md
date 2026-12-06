# Proposal: migrate-auth-to-shared-middleware

## Why

Публичный HTTP-порт auth — единственный сервис, где аутентификация до сих пор сделана императивно: `getValidatedAuthContext` скопирован в 8 хендлеров. В копиях живут два бага: битый JWT даёт 500 вместо 401 (в `errProcessing` нет ветки для JWT-ошибок), а при недостатке прав `errProcessing` вызывается дважды (двойной `WriteHeader`). question и reporting уже переведены на общий middleware из toolkit (oc5.2), auth — последний.

## What Changes

- Публичный HTTP-порт auth переводится на общий `NewIntrospectMiddleware` из toolkit — единый механизм аутентификации для всех сервисов.
- В toolkit-мiddleware добавляется опция пропуска путей (`WithSkipPaths`) для публичных маршрутов: `signin` и `dynamic-registration` остаются без токена.
- Права переносятся из тел хендлеров в декларации `Routes()` (механизм `Route.Rights` уже реализован в oc5.3 блок 1).
- `getValidatedAuthContext` и его вызовы удаляются из всех хендлеров.
- Ответы об ошибках от middleware аутентификации и проверки прав унифицируются: JSON-тело `{"status_code", "err_msg"}` через общий хелпер toolkit (вместо plain text от `http.Error`).
- Исправление: невалидный/просроченный JWT, удалённый пользователь → **401** (сейчас 500). Двойной `WriteHeader` исчезает вместе с удалением метода.

## Capabilities

### New Capabilities

- `auth-http-access`: аутентификация и авторизация запросов к публичному HTTP-API auth-сервиса.

### Modified Capabilities

(пусто — существующих спек нет, это первая)

## Impact

- `auth/internal/port/http/public/server.go` — удаление `getValidatedAuthContext`, права в `Routes()`, ветка 401 в `errProcessing`;
- `auth/pkg/application/application.go` — wiring middleware;
- новый адаптер `middleware.Introspector` внутри auth (над `NewIntrospectedCommand`);
- `toolkit/pkg/middleware/introspection.go` — опция `WithSkipPaths`;
- `toolkit` — общий хелпер записи JSON-ошибки, перевод на него middleware и `requireRights`;
- L2-тесты: ожидания 401/403 для auth-эндпоинтов.
