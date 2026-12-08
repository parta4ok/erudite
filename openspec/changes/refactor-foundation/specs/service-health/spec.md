## ADDED Requirements

### Requirement: Liveness

Каждый сервис (`auth`, `question`, `reporting`, `notificationhub`) SHALL отвечать на `GET /health/live` кодом 200 без обращения к внешним зависимостям и без аутентификации.

#### Scenario: Процесс запущен

- **WHEN** выполняется `GET /health/live` любого сервиса
- **THEN** возвращается 200 с телом `{"status":"ok"}` и `Content-Type: application/json`

#### Scenario: Зависимость недоступна

- **WHEN** база данных остановлена, выполняется `GET /health/live` сервиса auth
- **THEN** возвращается 200: liveness отражает состояние процесса, а не зависимостей

### Requirement: Readiness

Каждый сервис SHALL отвечать на `GET /health/ready` без аутентификации: 200, когда все настроенные внешние зависимости доступны, и 503 с телом `{"status":"degraded","dependencies":["<name>", ...]}` — иначе. Зависимости: PostgreSQL для `auth` и `question`; NATS для сервисов, использующих брокер; gRPC auth для `question` и `reporting`.

#### Scenario: Все зависимости доступны

- **WHEN** выполняется `GET /health/ready` при доступных зависимостях
- **THEN** возвращается 200 с телом `{"status":"ok"}`

#### Scenario: База данных недоступна

- **WHEN** база данных остановлена, выполняется `GET /health/ready` сервиса auth
- **THEN** возвращается 503 с телом, перечисляющим `postgres` в `dependencies`

### Requirement: Оркестрация использует health

Docker Compose SHALL использовать `GET /health/live` как healthcheck контейнеров приложений; приложения SHALL стартовать после успешного завершения миграций PostgreSQL (миграции выполняются отдельным сервисом с условием `service_completed_successfully`).

#### Scenario: Старт стенда

- **WHEN** выполняется `task services:run`
- **THEN** миграции применяются до старта приложений, все контейнеры приложений становятся healthy
