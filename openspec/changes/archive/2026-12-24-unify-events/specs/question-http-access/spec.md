# Spec Delta

## ADDED Requirements

### Requirement: Форма результата сессии в HTTP

Результат сессии в ответах `POST /kvs/v1/{session_id}/complete_session` и `GET /kvs/v1/completed_sessions` SHALL сохранять прежнюю форму: `is_success` (логическое) и `grade` (строка) с прежними значениями.

#### Scenario: Сданная сессия

- **WHEN** владелец завершает сессию с оценкой не ниже порога сдачи
- **THEN** ответ содержит `is_success: true` и `grade` вида `75.00 percents` (оценка с двумя знаками)

#### Scenario: Истёкшая сессия

- **WHEN** сессия завершается после истечения времени
- **THEN** ответ содержит `is_success: false` и `grade: "session expired"`
