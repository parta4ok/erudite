# Design: reporting-notification-resilience

## Context

JetStream-потребители (`session-consumer`, `report-consumer`) создаются мигратором с `MaxDeliver = -1`, `AckExplicit`. Потребители вызывают `Nak()` без задержки. NotificationHub: `TelegramNotifier` создаёт `BotAPI` в конструкторе, цепочка `telegram → mail` собрана в wiring. Email-адаптер собирает MIME вручную, вкладение `application/octet-stream`, тема = `event.Kind()`.

## Goals / Non-Goals

- Goal: постоянные ошибки не крутятся вечно; временные — повторяются с backoff; дубли не дают двойных отчётов.
- Goal: тестовый стенд без внешних side-effects.
- Non-goal: DLQ-стрим (терминальное подтверждение + лог достаточно для текущего масштаба; DLQ — при появлении потребности), retry-политики на уровне HTTP, rate-limit регистрации.

## Decisions

### D1: Backoff на стороне потребителя через `NakWithDelay`

`MaxDeliver = 5` в конфигурации потребителей (мигратор). `toolkit/pkg/port/nats` обрабатывает результат handler'а: `Handler` возвращает `error`; порт различает терминальные (`errors.Is(err, ErrTerminal)`, sentinels сервисов мапятся в него) и временные ошибки: терминальные — `Ack` + error-лог; временные — `NakWithDelay(backoff(delivery))` где `backoff = 5s·2^n`, при `metadata.NumDelivered >= max` — `Ack` + error-лог. Логика ack/nak уходит из consumer'ов сервисов в toolkit (сегодня каждый consumer дублирует её с разными ошибками).

### D2: Дедуп в reporting — in-memory LRU по `session_id`

Один экземпляр reporting; дедуп — `sync.Map`/LRU ограниченного размера (10k) с отметкой при приёме задачи и очисткой при терминальном исходе. Персистентный дедуп (таблица) — если появится второй экземпляр или требование на восстановление после рестарта; фиксируется как ограничение.

### D3: Режим `sink` — адаптер, а не флаг в notifier'ах

`notifier/sink.Notifier` реализует `cases.Notifier`, логирует событие и возвращает nil. Выбирается в wiring по `notifiers.mode`; цепочка строится по `notifiers.chain` из конфига, порядок и состав — данные. L2-профиль compose задаёт `NOTIFICATIONHUB_NOTIFIERS_MODE=sink`.

### D4: Ленивая инициализация каналов

`TelegramNotifier` создаёт клиент при первом `Notify` (`sync.Once`, ошибка инициализации = ошибка канала → следующий канал). SMTP-соединение и так создаётся на отправку. Секреты (`TG_BOT_TOKEN`, `MAIL_PASSWORD`) читаются лениво: их отсутствие — ошибка канала, а не старта.

### D5: Письмо

Тема — из события (`ReportReady` получает `title`), вложение `text/html; charset=utf-8; name="<kind>.html"`, `Content-Disposition: attachment`. MIME собирается через `mime/multipart` без ручной записи заголовков в буфер.

### D6: Нормализация контактов

`entities.NewUser` приводит ключи к нижнему регистру и `strings.TrimPrefix(v, "@")` для telegram; список синонимов (`mail`, `e-mail`, `почта`…) остаётся, но проверяется после нормализации.

## Risks / Trade-offs

- **In-memory дедуп** — теряется при рестарте: повтор после рестарта даст второй отчёт; приемлемо для писем, зафиксировано.
- **Терминальное подтверждение без DLQ** — потерянные события видны только в логах; DLQ добавляется отдельным change при необходимости.
- **Миграция NATS-конфигурации потребителей** — мигратор обновляет существующего потребителя только если он есть; `UpdateConsumer` для `MaxDeliver` добавляется в `ConsumerMigration.Apply`.
