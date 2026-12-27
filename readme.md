# Erudite — Study & Self-Testing Platform

Backend-платформа для самопроверки и персонального обучения студентов: генерация тестовых сессий по темам, проверка ответов, уведомления и отчётность для менторов.

## Архитектура

Четыре независимых Go-сервиса, взаимодействующих синхронно (REST/gRPC) и асинхронно (NATS):

- **Auth** — аутентификация (JWT), пользователи, группы, права доступа
- **Question** — темы, вопросы, тестовые сессии, генерация результата
- **Reporting** — формирование отчётов для менторов по завершённым сессиям
- **NotificationHub** — доставка уведомлений (email, Telegram)

### Сценарий прохождения теста

```mermaid
sequenceDiagram
    actor S as Student
    participant A as Auth
    participant Q as Question
    participant NATS as NATS
    participant R as Reporting
    participant N as NotificationHub
    actor M as Mentor

    S ->> A: login
    A -->> S: jwt

    S ->> Q: GetTopics(jwt)
    Q ->> A: introspect(jwt)
    A -->> Q: user claims
    Q -->> S: available topics

    S ->> Q: StartSession(jwt, topics)
    Q ->> A: introspect(jwt)
    A -->> Q: user claims
    Q -->> S: session (questions)

    S ->> Q: CompleteSession(answers)
    Q ->> Q: grade session
    Q -->> S: session result
    Q ->> NATS: publish sessions.result (async)

    NATS ->> R: sessions.result
    activate R
    R ->> A: get mentor/group by student (gRPC)
    A -->> R: mentor, group
    R ->> R: build report
    R ->> NATS: publish report.* (async)
    deactivate R

    NATS ->> N: report.*
    activate N
    N ->> M: deliver via notifier chain (email, telegram, ...)
    deactivate N
```

Question ничего не знает о Reporting и NotificationHub напрямую — оба подписаны на события в NATS и обрабатывают их независимо.

## Возможности

- Автоматическая генерация тестовых сессий по выбранным темам
- Типы вопросов: одиночный выбор, множественный выбор, true/false
- Ограничение времени на выполнение сессии, порог успешной сдачи
- Управление пользователями и группами: создание/удаление пользователей, назначение прав
- Отчёты для менторов по пройденным темам студентов
- Уведомления о результатах сессии через цепочку нотификаторов (email, Telegram)
- Распределённая трассировка запросов (OpenTelemetry + Jaeger)

## Права доступа

- Права выдаются пользователю явно при создании и изменении и хранятся как набор строк; единый словарь имён — `toolkit/pkg/accessor`, неизвестное право отвергается (400)
- Роли: администратор (`admin`) — единственный, кто может создавать, удалять и изменять пользователей и создавать группы; ментор (`mentor`) — получает отчёты по студентам своей группы; студент (`student`)
- Точечные права: `unlimited_sessions` — без дневного лимита сессий; `get_report` — отчёты ментора
- Базовые действия (просмотр тем, запуск и завершение сессии, история сессий) доступны всем аутентифицированным пользователям
- Последнего администратора нельзя удалить и лишить права `admin` (409); пароль — не короче 8 символов (иначе 422); название группы уникально — занятое даёт 409

## Контракты

OpenAPI/gRPC-спецификации сервисов — в [`./api`](./api).

## Стек

- Go 1.27
- PostgreSQL 16
- NATS (JetStream) — асинхронный обмен событиями между сервисами
- REST (chi) и gRPC — синхронное межсервисное взаимодействие
- OpenTelemetry + Jaeger — распределённая трассировка
- golangci-lint 2
- Docker / docker compose
- GitHub Actions — CI
- Task — автоматизация команд разработки

## Тестирование

- Unit-тесты — без внешних зависимостей
- L1 — с контейнерами PostgreSQL и NATS: инфраструктуру поднимает docker compose, миграции применяют сервисы compose `nats-migrations` и `postgres-migrate` (`task l1_test`)
- L2 — с полным стендом сервисов и инфраструктуры (`task l2_test`)

## Быстрый старт

```bash
task services:run
```

Команда собирает образы, поднимает backend-сервисы, PostgreSQL, NATS и Jaeger, применяет миграции и ждёт готовности стенда (`up --wait`) — код выхода 0 означает, что стенд готов.

- Auth API: http://localhost:8090
- Question API: http://localhost:8080
- Reporting API: http://localhost:8070
- Jaeger UI: http://localhost:16686
- Порт состояния (`/health/live`, `/health/ready`):
    - auth: http://127.0.0.1:8060
    - question: http://127.0.0.1:8061
    - reporting: http://127.0.0.1:8062
    - notificationhub: http://127.0.0.1:8063

### Учётная запись администратора по умолчанию

- Логин: `admin@kvs.ru`
- Пароль: `password123`

> Frontend разрабатывается в отдельном репозитории и не входит в этот проект.

## Планы

- CQRS для Reporting: локальная read-модель вместо синхронных запросов к Question (в разработке)
- Мониторинг метрик
- Расширение контрактов для быстрого добавления вопросов и тем
- Взаимодействие со студентом через Telegram-бота

## Лицензия

[MIT](./LICENSE)

## Контакты

parta4ok@google.com
