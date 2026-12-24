# Proposal: reporting-notification-resilience

## Why

NotificationHub при старте обязана подключиться к Telegram (иначе падает), порядок и состав нотификаторов захардкожены, сообщения без контактов молча теряются, письмо уходит вложением `application/octet-stream` с технической темой. L2-тесты отправляют реальные письма и telegram на личные контакты разработчика — каждый прогон CI имеет побочные эффекты.

## What Changes

- NotificationHub: режим `sink` (логирование вместо отправки) для тестового профиля compose; ленивая инициализация Telegram при первом использовании; цепочка нотификаторов и их порядок — из конфигурации; отсутствие контакта — предупреждение с идентификатором получателя (не молча); письмо — вложение `text/html; charset=utf-8` с человекочитаемой темой.
- L2-профиль compose использует `sink`, персональные контакты из тестов удалены.
- Снято change `resilient-report-delivery` (`../resilient-report-delivery/`): подтверждение сообщения после работы, повторы с паузой, окончательные исходы события, защита от повтора отчёта.

## Capabilities

### New Capabilities

- `notification-delivery`: доставка уведомлений по каналам контактов получателя, цепочка каналов из конфигурации, режим `sink`, старт без внешних каналов.

### Modified Capabilities

- Нет: дельта `report-delivery` снята — подтверждение, повторы и защита от повтора отчёта закрыты change `resilient-report-delivery`.

## Impact

- notificationhub: `pkg/application`, `internal/adapter/notifier/*`, `internal/adapter/config`, `internal/cases/notifier.go`, `deployment/notificationhub.yaml`, новый адаптер `notifier/sink`
- `docker-compose.yml` (профиль `l2`), `test/l2/*` (контакты, ассерты)
- Спека и дизайн дополняются до начала реализации
