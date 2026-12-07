# Tasks: enforce-ownership

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

## 1. Toolkit

- [x] 1.1 `accessor.Subject(ctx context.Context) (string, bool)` — субъект из клеймs в контексте (+ юнит-тест: есть клеймs/нет клеймs/пустой субъект)

## 2. Question: субъект из токена

- [x] 2.1 Пути: `POST /start_session` (без user_id), `POST /{session_id}/complete_session`, `GET /completed_sessions`; в handlers `user_id` заменяется на `accessor.Subject(ctx)`; swagger-аннотации обновить (`@Router`, убрать `@Param user_id`)
- [x] 2.2 `Service` интерфейс порта: `CompleteSession(ctx, sessionID, requesterID, answers)`; handlers передают субъект

## 3. Question: ownership сессии в cases

- [x] 3.1 `SessionServiceBase.CompleteSession` принимает `requesterID`; после загрузки сессии сверка с `session.GetUserID()`, несовпадение → `entities.ErrForbidden` до изменения данных; интерфейс cases обновить; моки перегенерировать
- [x] 3.2 Юнит-тесты cases: чужая сессия → ErrForbidden, данные не сохраняются; своя — успех

## 4. Reporting: ментор из токена

- [x] 4.1 Путь `GET /passed-topics` (без mentor_id); mentorID = субъект из контекста; swagger-аннотации обновить

## 5. Спецификации

- [x] 5.1 `task swagger` (question public, reporting) — перегенерировать swagger.json, закоммитить генерату

## 6. Тесты L2

- [x] 6.1 Обновить URL в `test/l2` (убрать user_id из путей студента)
- [x] 6.2 Негативные кейсы: пользователь B завершает сессию пользователя A → 403; completed_sessions возвращает только свои данные

## 7. Проверка

- [x] 7.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [x] 7.2 `task l2_test` — зелёный
