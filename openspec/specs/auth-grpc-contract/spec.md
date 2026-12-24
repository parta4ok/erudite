# auth-grpc-contract Specification

## Purpose

Определяет контракт gRPC сервиса auth для потребителей монорепозитория: форма запросов и ответов, сообщение об ошибках статус-кодами и опциональный ментор в связке студент — получатель отчёта.

## Requirements


### Requirement: Ошибки через статус-коды

Все RPC `AuthService` (`Introspect`, `GetLinkedUsers`, `GetMentorGroups`, `GetUserByID`, `GetGroupTitleByID`) SHALL сообщать об ошибках статус-кодами и НЕ SHALL включать сообщение `Error` в полезную нагрузку: пустой идентификатор → `InvalidArgument`; пользователь, студент, группа или связка не найдены → `NotFound`; невалидный токен или удалённый пользователь при интроспекции → `Unauthenticated`; сбой хранилища → `Internal`. Текст статус-кода SHALL описывать причину отказа.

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

Поля всех сообщений `auth.proto` — запросов и ответов — SHALL быть в `snake_case` (`recipient`, `student`, `user`, `group`); сообщения-запросы SHALL именоваться `<Rpc>Request` и нести одно поле-идентификатор: `GetLinkedUsersRequest.student_id`, `GetMentorGroupsRequest.mentor_id`, `GetUserByIDRequest.user_id`, `GetGroupTitleByIDRequest.group_id`. Имя студента в составе групп SHALL передаваться полем `username`; поле `name` SHALL отсутствовать.

#### Scenario: Имена полей в сгенерированном коде

- **WHEN** выполняется `task grpc:generate`
- **THEN** Go-поля запросов имеют вид `UserId`, `GroupId`, `MentorId`, `StudentId`; поля `UserID`, `LinkedID`, `MentorID`, `GroupID` и `Error` отсутствуют

#### Scenario: Имя студента в группе

- **WHEN** `GetMentorGroups` возвращает группы со студентами
- **THEN** каждый студент несёт имя пользователя в поле `username`; поля `name` нет

### Requirement: Опциональный ментор в связке

`GetLinkedUsers` SHALL возвращать статус OK с незаполненным `recipient` (ментором студента), когда студент не принадлежит группе или у группы нет ментора; `student` при этом SHALL быть заполнен.

#### Scenario: Студент без ментора

- **WHEN** вызывается `GetLinkedUsers` для студента без группы
- **THEN** статус OK, `student` заполнен, `recipient` не заполнен
