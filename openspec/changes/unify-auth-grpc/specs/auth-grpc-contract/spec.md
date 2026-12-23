# Spec Delta

## Purpose

Определяет контракт gRPC сервиса auth для потребителей монорепозитория: форма запросов и ответов, сообщение об ошибках статус-кодами и перевод статус-кодов в ошибки сервиса — собственные ошибки клиента toolkit, sentinel-ошибки сервиса в адаптере потребителя.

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

### Requirement: Клиент переводит статус-коды в свои ошибки

Клиент toolkit (`toolkit/pkg/auth/client`) SHALL переводить статус-коды gRPC в собственные sentinel-ошибки пакета одной таблицей: `InvalidArgument` → `ErrInvalidParam`, `NotFound` → `ErrNotFound`, любой иной код и транспортный сбой → `ErrInternal`. `Introspect` клиент SHALL возвращать без перевода: потребители интроспекции различают отказ по статус-коду, как сегодня.

#### Scenario: NotFound из auth

- **WHEN** auth возвращает `NotFound` на `GetUserByID`
- **THEN** клиент возвращает ошибку, для которой `errors.Is` истинно для `ErrNotFound` пакета клиента

#### Scenario: Остальные коды

- **WHEN** auth возвращает `InvalidArgument`, `Unauthenticated` или любой иной код (`Unavailable`, `DeadlineExceeded`)
- **THEN** клиент возвращает соответственно `ErrInvalidParam`, `ErrInternal`, `ErrInternal`

#### Scenario: Транспортный сбой

- **WHEN** соединение с auth закрыто до ответа
- **THEN** клиент возвращает `ErrInternal`, без паники

### Requirement: Ошибка адаптера хранит sentinel-ошибку и причину

Адаптер сервиса-потребителя SHALL переводить ошибку клиента в sentinel-ошибку своего сервиса (`ErrInvalidParam`, `ErrNotFound`, `ErrInternal`) одной таблицей и НЕ SHALL разбирать статус-коды. Ошибка адаптера SHALL хранить sentinel-ошибку сервиса в цепочке: `errors.Is` находит её через дальнейшие обёртки потребителя; текст статус-кода SHALL сохраняться в сообщении ошибки.

#### Scenario: Цепочка сохраняется

- **WHEN** auth возвращает `NotFound` с текстом причины, и cases сервиса заворачивает ошибку адаптера с сохранением цепочки
- **THEN** `errors.Is` находит `ErrNotFound` сервиса через обёртку cases, а текст ошибки содержит текст причины
