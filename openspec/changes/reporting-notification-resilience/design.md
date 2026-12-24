# Design: reporting-notification-resilience

## Context

NotificationHub: `TelegramNotifier` создаёт `BotAPI` в конструкторе, цепочка `telegram → mail` собрана в wiring. Email-адаптер собирает MIME вручную, вкладение `application/octet-stream`, тема = `event.Kind()`.

## Goals / Non-Goals

- Goal: тестовый стенд без внешних side-effects.
- Non-goal: retry-политики на уровне HTTP, rate-limit регистрации.
- Non-goal: подтверждение сообщения после работы, повторы, окончательные исходы и защита от повтора отчёта — change `resilient-report-delivery` (`../resilient-report-delivery/design.md`). Решения D1 (backoff потребителя) и D2 (дедуп в памяти) из этого файла сняты; нумерация оставшихся решений не переносится.

## Decisions

### D3: Режим `sink` — адаптер, а не флаг в notifier'ах

`notifier/sink.Notifier` реализует `cases.Notifier`, логирует событие и возвращает nil. Выбирается в wiring по `notifiers.mode`; цепочка строится по `notifiers.chain` из конфига, порядок и состав — данные. L2-профиль compose задаёт `NOTIFICATIONHUB_NOTIFIERS_MODE=sink`.

### D4: Ленивая инициализация каналов

`TelegramNotifier` создаёт клиент при первом `Notify` (`sync.Once`, ошибка инициализации = ошибка канала → следующий канал). SMTP-соединение и так создаётся на отправку. Секреты (`TG_BOT_TOKEN`, `MAIL_PASSWORD`) читаются лениво: их отсутствие — ошибка канала, а не старта.

### D5: Письмо

Тема — из события (`ReportReady` получает `title`), вложение `text/html; charset=utf-8; name="<kind>.html"`, `Content-Disposition: attachment`. MIME собирается через `mime/multipart` без ручной записи заголовков в буфер.

### D6: Нормализация контактов

`entities.NewUser` приводит ключи к нижнему регистру и `strings.TrimPrefix(v, "@")` для telegram; список синонимов (`mail`, `e-mail`, `почта`…) остаётся, но проверяется после нормализации.

## Risks / Trade-offs

Риски подтверждения, повторов и дедупа — `resilient-report-delivery` (`../resilient-report-delivery/design.md`, Risks / Trade-offs). Собственные риски решений D3–D6 в этом design не записаны.
