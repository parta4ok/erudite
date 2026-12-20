## ADDED Requirements

### Requirement: Единый версионированный контракт

Все события, публикуемые между сервисами через NATS, SHALL определяться в едином пакете `toolkit/pkg/events/v1` (типы, константы `event_type`, субъекты). Конверт события SHALL содержать поля `event_type`, `version` (константа `"1"`), `occurred_at` (RFC 3339) и `payload`. Дублирование структур событий в сервисах SHALL отсутствовать.

#### Scenario: Событие читается по контракту

- **WHEN** consumer получает сообщение с `version`, отличной от `"1"`
- **THEN** сообщение подтверждается и логируется как неподдерживаемая версия, без паники и повторной доставки

#### Scenario: Дубликаты отсутствуют

- **WHEN** выполняется поиск структур событий вне `toolkit/pkg/events/v1`
- **THEN** находятся только ссылки на контракт

### Requirement: Событие завершения сессии

`SessionCompleted` (subject `sessions.result`) SHALL нести: `user_id`, `topics`, `questions` — список с `question_id`, `subject`, `variants`; `answers` — список с `question_id`, `selections`; `status` — одно из `passed | failed | expired`; `score` — число 0–100. Вопросы и ответы SHALL ключироваться `question_id`, а не текстом.

#### Scenario: Одинаковые тексты вопросов

- **WHEN** в сессии два вопроса имеют одинаковый `subject`
- **THEN** в отчёте присутствуют оба вопроса с ответами на каждый

#### Scenario: Просроченная сессия

- **WHEN** сессия завершена после истечения времени
- **THEN** `status = expired`, `score = 0`, `passed = false`

### Requirement: Событие готовности отчёта

`ReportReady` (subject `report.<kind>`) SHALL нести `kind` (`session_result | passed_topics`), `format` (`html`), `content` (UTF-8 текст), `recipient` с `id` и `contacts` (ключи — нормализованные имена каналов: `email`, `telegram`).

#### Scenario: Уведомление по контакту

- **WHEN** `recipient.contacts` содержит `email`
- **THEN** notificationhub доставляет `content` как вложение `text/html` с именем `<kind>.html`
