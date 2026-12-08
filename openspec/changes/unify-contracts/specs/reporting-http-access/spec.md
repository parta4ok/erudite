## MODIFIED Requirements

### Requirement: Отчёты ментора по субъекту токена

`GET /reporting/v1/passed-topics` SHALL принимать запрос на отчёт по группам ментора — субъекта токена и возвращать 202 Accepted с пустым телом: отчёт формируется асинхронно и доставляется через notificationhub. Идентификатор ментора из пути не принимается. Эндпоинт SHALL требовать право `get_report`.

#### Scenario: Ментор получает свои отчёты

- **WHEN** пользователь с правом `get_report` вызывает `GET /reporting/v1/passed-topics`
- **THEN** система ставит задачу в очередь и возвращает 202; отчёт доставляется ментору через notificationhub

#### Scenario: Отчёты без права недоступны

- **WHEN** аутентифицированный пользователь без права `get_report` вызывает `GET /reporting/v1/passed-topics`
- **THEN** система возвращает 403

#### Scenario: Очередь переполнена

- **WHEN** очередь задач заполнена и запрос не может быть принят
- **THEN** система возвращает 503

## ADDED Requirements

### Requirement: Единообразное тело ошибки

Все ответы об ошибках (4xx/5xx) HTTP-API reporting SHALL нести тело `{"status_code": <int>, "err_msg": "<string>"}` с `Content-Type: application/json`, сформированное единой функцией toolkit; `ErrForbidden` SHALL мапиться в 403.

#### Scenario: Ошибка без права

- **WHEN** запрос отклоняется по правам на маршруте
- **THEN** тело ответа содержит `err_msg`
