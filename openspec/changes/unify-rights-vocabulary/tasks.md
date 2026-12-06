# Tasks: unify-rights-vocabulary

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

## 1. Toolkit: словарь прав

- [x] 1.1 Создать `toolkit/pkg/accessor/rights.go` с константами: `RoleAdmin`, `RoleMentor`, `RoleStudent`, `RightUnlimitedSessions`, `RightGetReport`

## 2. Question: базовые эндпоинты без прав

- [x] 2.1 В `Routes()` question убрать `Rights` у четырёх базовых роутов; удалить константы `rightViewTopicList`, `rightStartSession`, `rightCompleteSession`, `rightViewCompletedSessions`, `rightInfinitySessionsStart`
- [x] 2.2 В `StartSession` заменить проверку лимита через `checkUserRights` на чтение claims из ctx + `slices.Contains(claims.Rights, accessor.RightUnlimitedSessions)`
- [x] 2.3 Удалить из question: поле `accessor`, `WithAccessor`, `checkUserRights`, интерфейс `Accessor` + мок; в `question/pkg/application` — `initAccessor` и передачу acc

## 3. Auth и Reporting: константы из словаря

- [x] 3.1 В auth `server.go` заменить `right_admin`/`right_mentor` на `accessor.RoleAdmin`/`accessor.RoleMentor` (удалить локальные константы)
- [x] 3.2 В reporting `server.go` заменить `rightGetReport` на `accessor.RightGetReport` (удалить локальную константу)

## 4. Миграция данных

- [x] 4.1 Up-миграция: rename `inifinity_session_start` → `unlimited_sessions`; удалить устаревшие права (`view_topic_list`, `start_session`, `complete_session`, `view_completed_sessions`, `add_user`, `delete_user`) через `array_remove`
- [x] 4.2 Down-миграция: обратный rename; в комментарии зафиксировать, что удалённые права не восстанавливаются

## 5. Документация

- [x] 5.1 README, раздел «Права доступа»: роли и точечные права из словаря, базовые действия — всем аутентифицированным

## 6. Проверка

- [x] 6.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [x] 6.2 `task l2_test` — зелёный (студент из сида с единственным правом `student` проходит topics/сессии; вторая сессия без `unlimited_sessions` → 403; админ с правом → сверх лимита 201)
- [x] 6.3 `grep -rn "inifinity" .` — пусто; `grep -rn "view_topic_list" --include="*.go"` — пусто
