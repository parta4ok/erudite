# Proposal: reporting-notification-resilience

## Why

Потребители NATS настроены с `MaxDeliver = -1` и `Nak` без задержки: любая постоянная ошибка (SMTP недоступен, пользователь удалён, событие-дубль) превращается в бесконечную повторную доставку. NotificationHub при старте обязана подключиться к Telegram (иначе падает), порядок и состав нотификаторов захардкожены, сообщения без контактов молча теряются, письмо уходит вложением `application/octet-stream` с технической темой. Reporting не идемпотентен: повторное событие `sessions.result` даёт повторный отчёт. L2-тесты отправляют реальные письма и telegram на личные контакты разработчика — каждый прогон CI имеет побочные эффекты.

## What Changes

- Потребители: `MaxDeliver` ограничен, `Nak` с нарастающей задержкой (`NakWithDelay`), после лимита — терминальное подтверждение с ошибкой в логах; дедупликация в reporting по `session_id` события.
- NotificationHub: режим `sink` (логирование вместо отправки) для тестового профиля compose; ленивая инициализация Telegram при первом использовании; цепочка нотификаторов и их порядок — из конфигурации; отсутствие контакта — предупреждение с идентификатором получателя (не молча); письмо — вложение `text/html; charset=utf-8` с человекочитаемой темой.
- L2-профиль compose использует `sink`, персональные контакты из тестов удалены.

## Capabilities

### New Capabilities

- `notification-delivery`: доставка уведомлений по каналам контактов получателя, режимы и устойчивость.

### Modified Capabilities

- `report-delivery`: повторные доставки и задержки, идемпотентность.

## Impact

- `toolkit/nats/migrations/cmd/main.go` (конфигурация потребителей), `toolkit/pkg/port/nats` (backoff, обработка терминальных ошибок)
- reporting: `internal/port/nats/consumer.go`, `internal/cases/reporting_service.go` (дедуп), `deployment/reporting.yaml`
- notificationhub: `pkg/application`, `internal/adapter/notifier/*`, `internal/adapter/config`, `internal/cases/notifier.go`, `deployment/notificationhub.yaml`, новый адаптер `notifier/sink`
- `docker-compose.yml` (профиль `l2`), `test/l2/*` (контакты, ассерты)
- Спека и дизайн дополняются до начала реализации
