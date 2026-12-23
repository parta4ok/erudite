# reporting-http-access Specification

## Purpose

TBD - created by archiving change enforce-ownership. Update Purpose after archive.

## Requirements

### Requirement: Отчёты ментора по субъекту токена

`GET /reporting/v1/passed-topics` SHALL принимать запрос на отчёт по группам ментора — субъекта токена и возвращать 202 Accepted с пустым телом: отчёт формируется асинхронно и доставляется через notificationhub. Идентификатор ментора из пути не принимается. Эндпоинт SHALL требовать право `get_report`.

#### Scenario: Ментор получает свои отчёты

- **WHEN** пользователь с правом `get_report` вызывает `GET /reporting/v1/passed-topics`
- **THEN** система ставит задачу в очередь и возвращает 202 с пустым телом; отчёт доставляется ментору через notificationhub

#### Scenario: Отчёты без права недоступны

- **WHEN** аутентифицированный пользователь без права `get_report` вызывает `GET /reporting/v1/passed-topics`
- **THEN** система возвращает 403

#### Scenario: Очередь переполнена

- **WHEN** очередь задач заполнена и новый запрос не может быть принят
- **THEN** система сразу возвращает 503 с телом `{"status_code": 503, "err_msg": "service unavailable"}`; запрос не ставится в очередь, принятые ранее задачи выполняются

### Requirement: Единообразное тело ошибки

Все ответы об ошибках (4xx/5xx) HTTP-API reporting SHALL нести тело `{"status_code": <int>, "err_msg": "<string>"}` с `Content-Type: application/json`, сформированное единой функцией toolkit; `ErrForbidden` SHALL мапиться в 403.

#### Scenario: Ошибка без права

- **WHEN** запрос отклоняется по правам на маршруте
- **THEN** система возвращает 403 с телом, содержащим `err_msg`

#### Scenario: Обработчик без субъекта токена

- **WHEN** запрос к `GET /reporting/v1/passed-topics` достигает обработчика без субъекта токена в контексте
- **THEN** система возвращает 403 с телом, содержащим `err_msg`
