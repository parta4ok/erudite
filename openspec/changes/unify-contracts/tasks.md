# Tasks: unify-contracts

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

## 1. HTTP envelope и статусы

- [ ] 1.1 `toolkit/pkg/httpx`: `Error(w, err)` с таблицей маппинга из design D1; middleware интроспекции и `requireRights` переведены на неё
- [ ] 1.2 Все обработчики auth/question/reporting: удалить `errProcessing` и `dto.ErrorDTO`, заменить на `httpx.Error`
- [ ] 1.3 question: `ErrInvalidState` → 409 при повторном завершении (проверка состояния до `SetUserAnswer`), `ErrUnprocessibleEntity` → 422 (ответ без `question_id`, тема без вопросов — проверка в `CreateSession` до сохранения)
- [ ] 1.4 auth: signin → 200; reporting: `passed-topics` → 202, переполнение очереди → 503 (`ErrServiceUnavailable`); `ErrForbidden` в reporting → 403
- [ ] 1.5 DTO: `name`/`login` → `username` в `AddUserDTO`, `UpdateUserDTO`, `UserDTO`, `SigninRequestDTO`; `students_ids` → `student_ids`
- [ ] 1.6 auth: `GET /auth/v1/{user_id}/mentor-groups` → `GET /auth/v1/mentor-groups`, ментор из `accessor.Subject`; проверка `user_id` из fast-track удалена вместе с параметром

## 2. gRPC

- [ ] 2.1 `auth.proto`: удалить `Error`, `LinkedID`, `MentorID`, `UserID`, `GroupID`; поля → `snake_case` (`user_id`, `mentor_id`, `student_id`, `group_id`); `task grpc:generate`, генераты зафиксированы
- [ ] 2.2 gRPC-хендлер auth: ошибки через `status.Error` по таблице спеки; из ответов убраны `Error`
- [ ] 2.3 `toolkit/pkg/auth/client`: обёртки вызовов с маппингом кодов → sentinel-ошибки (`ErrNotFound`, `ErrInvalidParam`, `ErrUnauthorized`, `ErrInternal`)
- [ ] 2.4 question (`introspector/auth_service`), reporting (`adapter/auth_service`): убрать проверки `Error.message` и nil-guard'ы fast-track, перейти на ошибки клиента; `Recipient == nil` остаётся сигналом «нет ментора»

## 3. События

- [ ] 3.1 `toolkit/pkg/events/v1`: конверт (`event_type`, `version`, `occurred_at`, `payload`), типы `SessionCompleted`, `ReportReady`, `DynamicRegistrationStarted`, константы субъектов
- [ ] 3.2 question: `SessionResult` домена — `Score float64`, `Status` (`passed|failed|expired`), вопросы/ответы списками по `question_id`; outbox payload и `GetAllCompletedUserSessions` DTO — по контракту; `toolkit/pkg/broker/nats/dto.go`, `question/pkg/dto/broker_message.go`, `reporting/pkg/dto/{session_result,report_event}_dto.go` удалены
- [ ] 3.3 reporting: consumer и publisher на контракт; HTML-рендеринг итерирует список вопросов в порядке сессии
- [ ] 3.4 notificationhub: consumer на контракт; `NormalEvent` принимает `content`; контакты — нормализованные ключи
- [ ] 3.5 auth: publisher `DynamicRegistrationStarted` на контракт

## 4. Swagger и drift-check

- [ ] 4.1 `task swag_gen`: аннотации обработчиков приведены к новым путям/кодам/DTO; устранена перепутанность файлов `api/http/v1/question/{public,private}` (публичный — `/topics`, `/start_session`, `/{session_id}/complete_session`, `/completed_sessions`; приватный — `/passed_topics`); `ErrorDTO` в сваггере — по envelope
- [ ] 4.2 CI: job `contracts` (`task grpc:generate && task swag_gen && git diff --exit-code -- api/`), `build-services` зависит от него

## 5. Проверка

- [ ] 5.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [ ] 5.2 L2: signin → 200; повторное завершение → 409; `passed-topics` → 202; `mentor-groups` без параметра; тело любой ошибки содержит `err_msg`; ответ без `question_id` → 422
- [ ] 5.3 `task grpc:generate && task swag_gen` — без диффа; два вопроса с одинаковым текстом в отчёте сохраняются
