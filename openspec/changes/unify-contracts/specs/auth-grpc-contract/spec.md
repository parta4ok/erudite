## ADDED Requirements

### Requirement: Ошибки через статус-коды

Все RPC `AuthService` (`Introspect`, `GetLinkedUsers`, `GetMentorGroups`, `GetUserByID`, `GetGroupTitleByID`) SHALL сообщать об ошибках через gRPC статус-коды и НЕ SHALL включать сообщения `Error` в полезную нагрузку: пустой или некорректный идентификатор → `InvalidArgument`; пользователь, группа или связка не найдены → `NotFound`; невалидный токен или удалённый пользователь при интроспекции → `Unauthenticated`; сбой хранилища → `Internal`.

#### Scenario: Пользователь не найден

- **WHEN** вызывается `GetUserByID` с несуществующим `user_id`
- **THEN** возвращается статус `NotFound`, полезная нагрузка не содержит данных пользователя

#### Scenario: Пустой идентификатор

- **WHEN** вызывается `GetMentorGroups` с пустым `mentor_id`
- **THEN** возвращается статус `InvalidArgument`

#### Scenario: Хранилище недоступно

- **WHEN** база данных недоступна при любом RPC
- **THEN** возвращается статус `Internal`

### Requirement: Именование полей

Поля сообщений `auth.proto` SHALL следовать `snake_case`; идентификаторы в запросах именоваться `<сущность>_id` (`user_id`, `group_id`, `mentor_id`, `student_id`).

#### Scenario: Имена полей в сгенерированном коде

- **WHEN** выполняется `task grpc:generate`
- **THEN** сгенерированные Go-поля имеют вид `UserId`, `GroupId`, `MentorId`; поля `UserID`, `LinkedID`, `MentorID` отсутствуют

### Requirement: Опциональный ментор в связке

`GetLinkedUsers` SHALL возвращать статус OK с пустым сообщением `mentor`, когда студент не принадлежит группе или у группы нет ментора; `student` при этом заполнен.

#### Scenario: Студент без ментора

- **WHEN** вызывается `GetLinkedUsers` для студента без группы
- **THEN** статус OK, `student` заполнен, `mentor` отсутствует

### Requirement: Клиенты мапят коды в ошибки домена

Клиенты toolkit (`toolkit/pkg/auth/client`) SHALL преобразовывать статус-коды в sentinel-ошибки потребителей (`ErrNotFound`, `ErrInvalidParam`, `ErrUnauthorized`, `ErrInternal`) с сохранением цепочки через `pkg/errors`.

#### Scenario: NotFound из auth

- **WHEN** auth возвращает `NotFound` на `GetUserByID`
- **THEN** клиент возвращает ошибку, для которой `errors.Is(err, entities.ErrNotFound)` истинно
