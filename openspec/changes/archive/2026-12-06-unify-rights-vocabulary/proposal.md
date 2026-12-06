# Proposal: unify-rights-vocabulary

## Why

В проекте два несогласованных словаря прав. README обещает «3 роли по соглашению, базовые права — всем аутентифицированным», а код question требует пять явно выданных строк (`view_topic_list`, `start_session`, `complete_session`, `view_completed_sessions`, `inifinity_session_start` — с опечаткой) у каждого студента. Имена прав — приватные константы в каждом сервисе. Выдача нового права требует ручного редактирования каждого пользователя; сид содержит мёртвые права (`add_user`, `delete_user`), которые ни один эндпоинт не проверяет.

## What Changes

- Единый словарь прав в toolkit: роли `admin`/`mentor`/`student` + точечные права `unlimited_sessions`, `get_report`. Приватные константы сервисов удаляются.
- Базовые эндпоинты question (topics, start/complete session, completed_sessions) становятся доступными любому аутентифицированному пользователю — специальных прав не требуют (дефолт `Route.Rights`).
- Лимит сессий: право `unlimited_sessions` проверяется по claims из контекста; императивный double-check и Accessor из question удаляются.
- **BREAKING** (только данные): право `inifinity_session_start` переименовано в `unlimited_sessions`; устаревшие базовые права и мёртвые `add_user`/`delete_user` удаляются из массивов прав пользователей миграцией.
- README, раздел «Права доступа», приводится в соответствие с реальностью.

## Capabilities

### New Capabilities

- `question-http-access`: доступ к публичному HTTP-API question — базовые эндпоинты для аутентифицированных, лимит сессий и право неограниченных сессий.

### Modified Capabilities

(пусто — поведение auth-http-access не меняется: админ-эндпоинты по-прежнему требуют `admin`, меняется только расположение констант)

## Impact

- `toolkit/pkg/accessor` — новый файл словаря прав;
- `question/internal/port/http/public/server.go` — права из Routes(), удаление Accessor/checkUserRights; wiring в `question/pkg/application`;
- `auth`/`reporting` — константы заменяются на toolkit-овые;
- `auth/deploy/migrations/postgres` — новая миграция (up/down);
- `readme.md` — раздел «Права доступа».
