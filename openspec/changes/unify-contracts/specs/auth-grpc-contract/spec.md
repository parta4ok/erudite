# Spec Delta

## Purpose

Определяет контракт gRPC сервиса auth для потребителей монорепозитория: форма запросов и ответов, сообщение об ошибках статус-кодами и единый перевод кодов в ошибки домена на стороне клиента toolkit.

## ADDED Requirements

### Requirement: Ошибки через статус-коды

Все RPC `AuthService` (`Introspect`, `GetLinkedUsers`, `GetMentorGroups`, `GetUserByID`, `GetGroupTitleByID`) SHALL сообщать об ошибках статус-кодами и НЕ SHALL включать сообщение `Error` в полезную нагрузку: пустой или некорректный идентификатор → `InvalidArgument`; пользователь, студент, группа или связка не найдены → `NotFound`; невалидный токен или удалённый пользователь при интроспекции → `Unauthenticated`; сбой хранилища → `Internal`. Текст статус-кода SHALL описывать причину отказа.

#### Scenario: Пользователь не найден

- **WHEN** вызывается `GetUserByID` с несуществующим `user_id`
- **THEN** RPC возвращает ошибку со статусом `NotFound` и непустым текстом, а не ответ с сообщением `Error`

#### Scenario: Студент не найден

- **WHEN** вызывается `GetLinkedUsers` с несуществующим `student_id`
- **THEN** RPC возвращает ошибку со статусом `NotFound`, а не ответ с сообщением `Error`

#### Scenario: Пустой идентификатор

- **WHEN** вызывается `GetMentorGroups` с пустым `mentor_id`
- **THEN** возвращается статус `InvalidArgument`

#### Scenario: Хранилище недоступно

- **WHEN** база данных недоступна при любом RPC
- **THEN** возвращается статус `Internal`

### Requirement: Именование полей

Поля всех сообщений `auth.proto` — запросов и ответов — SHALL быть в `snake_case` (`recipient`, `student`, `user`, `group`); сообщения-запросы SHALL именоваться `<Rpc>Request` и нести одно поле-идентификатор: `GetLinkedUsersRequest.student_id`, `GetMentorGroupsRequest.mentor_id`, `GetUserByIDRequest.user_id`, `GetGroupTitleByIDRequest.group_id`. `[З2-А]` Имя студента в составе групп SHALL передаваться полем `username`; поле `name` SHALL отсутствовать.

#### Scenario: Имена полей в сгенерированном коде

- **WHEN** выполняется `task grpc:generate`
- **THEN** Go-поля запросов имеют вид `UserId`, `GroupId`, `MentorId`, `StudentId`; поля `UserID`, `LinkedID`, `MentorID`, `GroupID` и `Error` отсутствуют

#### Scenario: Имя студента в группе

- **WHEN** `GetMentorGroups` возвращает группы со студентами `[З2-А]`
- **THEN** каждый студент несёт имя пользователя в поле `username`; поля `name` нет

### Requirement: Опциональный ментор в связке

`GetLinkedUsers` SHALL возвращать статус OK с незаполненным `recipient` (ментором студента), когда студент не принадлежит группе или у группы нет ментора; `student` при этом SHALL быть заполнен.

#### Scenario: Студент без ментора

- **WHEN** вызывается `GetLinkedUsers` для студента без группы
- **THEN** статус OK, `student` заполнен, `recipient` не заполнен

### Requirement: Клиенты мапят коды в ошибки домена

Клиент toolkit (`toolkit/pkg/auth/client`) SHALL переводить статус-коды всех RPC в ошибки домена одной таблицей: `InvalidArgument` → `ErrInvalidParam`, `NotFound` → `ErrNotFound`, `Unauthenticated` → `ErrUnauthorized`, любой иной код и транспортный сбой → `ErrInternal`. Сервисы-потребители SHALL сопоставлять ошибку клиента с sentinel-ошибкой и НЕ SHALL разбирать статус-коды. `[З4-А]` Ошибки клиента — те же значения, что sentinel-ошибки `entities` потребителей: перевод не требуется.

#### Scenario: NotFound из auth

- **WHEN** auth возвращает `NotFound` на `GetUserByID`
- **THEN** клиент возвращает ошибку, для которой `errors.Is(err, entities.ErrNotFound)` истинно `[З4-А]`

#### Scenario: Остальные коды

- **WHEN** auth возвращает `InvalidArgument`, `Unauthenticated` или любой иной код (`Unavailable`, `DeadlineExceeded`)
- **THEN** клиент возвращает соответственно `ErrInvalidParam`, `ErrUnauthorized`, `ErrInternal`

#### Scenario: Транспортный сбой

- **WHEN** соединение с auth закрыто до ответа
- **THEN** клиент возвращает `ErrInternal`, без паники

### Requirement: Ошибка клиента хранит sentinel-ошибку и причину

Ошибка клиента SHALL быть обёрткой sentinel-ошибки через `pkg/errors`: `errors.Is` находит sentinel-ошибку через дальнейшие обёртки потребителя, текст статус-кода SHALL сохраняться в сообщении ошибки.

#### Scenario: Цепочка сохраняется

- **WHEN** auth возвращает `NotFound` с текстом причины, и потребитель заворачивает ошибку клиента через `pkg/errors`
- **THEN** `errors.Is` находит `ErrNotFound` через обёртку потребителя, а текст ошибки клиента содержит текст причины
