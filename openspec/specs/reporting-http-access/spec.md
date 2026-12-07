# reporting-http-access Specification

## Purpose

TBD - created by archiving change enforce-ownership. Update Purpose after archive.

## Requirements

### Requirement: Отчёты ментора по субъекту токена

`GET /reporting/v1/passed-topics` SHALL возвращать отчёты по группам ментора, определённого субъектом токена; идентификатор ментора из пути не принимается. Эндпоинт SHALL требовать право `get_report`.

#### Scenario: Ментор получает свои отчёты

- **WHEN** пользователь с правом `get_report` вызывает `GET /reporting/v1/passed-topics`
- **THEN** система возвращает отчёты по группам этого ментора

#### Scenario: Отчёты без права недоступны

- **WHEN** аутентифицированный пользователь без права `get_report` вызывает `GET /reporting/v1/passed-topics`
- **THEN** система возвращает 403
