# question-http-access Specification

## Purpose

TBD - created by archiving change unify-rights-vocabulary. Update Purpose after archive.

## Requirements

### Requirement: Базовые эндпоинты доступны аутентифицированным

Эндпоинты `GET /kvs/v1/topics`, `POST /kvs/v1/{user_id}/start_session`, `POST /kvs/v1/{user_id}/{session_id}/complete_session`, `GET /kvs/v1/{user_id}/completed_sessions` SHALL быть доступны любому аутентифицированному пользователю без специальных прав. Отказ возможен только по аутентификации (401) или бизнес-правилам (лимит сессий), но не по отсутствию базовых прав.

#### Scenario: Студент с минимальными правами проходит тест

- **WHEN** аутентифицированный пользователь с единственным правом `student` вызывает `GET /kvs/v1/topics`
- **THEN** система возвращает 200 и список тем

#### Scenario: Неаутентифицированный запрос отклонён

- **WHEN** запрос к `GET /kvs/v1/topics` приходит без валидного токена
- **THEN** система возвращает 401

### Requirement: Лимит сессий и право неограниченных сессий

Система SHALL применять дневной лимит сессий к пользователям без права `unlimited_sessions` и снимать лимит для обладателей этого права. Проверка права SHALL выполняться по claims из контекста запроса без повторной интроспекции.

#### Scenario: Вторая сессия за день без права

- **WHEN** пользователь без права `unlimited_sessions`, исчерпавший дневной лимит, запускает новую сессию
- **THEN** система возвращает 403

#### Scenario: Обладатель права не ограничен лимитом

- **WHEN** пользователь с правом `unlimited_sessions` запускает новую сессию сверх дневного лимита
- **THEN** система создаёт сессию и возвращает 201

### Requirement: Единый словарь прав

Все имена прав и ролей, используемые сервисами для авторизации (`admin`, `mentor`, `student`, `unlimited_sessions`, `get_report`), SHALL определяться в едином словаре toolkit. Сервисы SHALL импортировать константы из словаря, а не объявлять собственные строки.

#### Scenario: Права в БД соответствуют словарю

- **WHEN** миграция данных применена
- **THEN** массивы прав пользователей содержат только имена из словаря toolkit; устаревшие имена (`inifinity_session_start`, `view_topic_list`, `start_session`, `complete_session`, `view_completed_sessions`, `add_user`, `delete_user`) отсутствуют
