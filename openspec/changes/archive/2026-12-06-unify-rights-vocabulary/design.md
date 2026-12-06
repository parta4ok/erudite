# Design: unify-rights-vocabulary

## Context

Права — произвольные строки в массиве `rights` пользователя. Имена размазаны по приватным константам сервисов: question — пять базовых прав и `inifinity_session_start` (опечатка), auth — `admin`/`mentor`, reporting — `get_report`. Механизм `Route.Rights` (toolkit-порт) уже проверяет права декларативно; после oc5.2/oc5.3 базовые эндпоинты question всё ещё требуют явно выданных строк, хотя README обещает их всем аутентифицированным.

## Goals / Non-Goals

- Goal: один словарь прав — один источник имён для всех сервисов.
- Goal: базовые эндпоинты question — по аутентификации, без выдачи специальных прав.
- Goal: данные (массивы прав в БД) приведены к словарю миграцией.
- Non-goal: изменение модели хранения прав (остаётся text[]).
- Non-goal: RBAC/иерархии ролей — роли остаются соглашением о наборах прав.

## Decisions

### D1: Словарь — константы в toolkit/pkg/accessor

Файл `rights.go`: `RoleAdmin`, `RoleMentor`, `RoleStudent`, `RightUnlimitedSessions`, `RightGetReport`. Правила импортов это разрешают (порты/адаптеры могут импортировать toolkit). Альтернатива — отдельный пакет `toolkit/pkg/rights` — отклонена: лишняя сущность, `accessor` уже место про права/клеймы.

### D2: Базовые эндпоинты question — без Rights в Routes()

`Route.Rights` пуст → дефолт «аутентифицирован» (реализовано в toolkit-порте). Константы `rightViewTopicList` и соседние удаляются. Лимит сессий: `StartSession` читает claims из ctx (`accessor.UserClaims`) и проверяет `slices.Contains(claims.Rights, accessor.RightUnlimitedSessions)`. Повторная интроспекция и `checkUserRights`/Accessor из question удаляются полностью (вquestion оставался только infinity-хак).

### D3: Миграция данных — SQL над text[]

Up: `UPDATE auth.users SET rights = array_replace(rights, 'inifinity_session_start', 'unlimited_sessions')`; удаление устаревших прав — `array_remove` по каждому имени. Down: обратный rename `unlimited_sessions` → `inifinity_session_start`; удалённые базовые/мёртвые права не восстанавливаются (они не проверяются ни одним эндпоинтом — восстановление не имеет смысла, зафиксировано в комментарии миграции).

### D4: README — раздел «Права доступа»

Переписать под фактическую модель: роли `admin`/`mentor`/`student`, точечные права `unlimited_sessions`, `get_report`; базовые действия — всем аутентифицированным.

## Risks / Trade-offs

- **Внешние системы с зашитым `inifinity_session_start`**: право нигде кроме БД не фигурирует (проверено grep'ом), риск только для ручных скриптов оператора — миграция переводит данные автоматически.
- **L2-тесты**: сидовые пользователи после миграции теряют базовые права — тесты должны остаться зелёными, поскольку базовые эндпоинты больше их не требуют; кейс «вторая сессия → 403» остаётся (студент без `unlimited_sessions`), кейс админа — 201 (право переименовано, семантика та же).
