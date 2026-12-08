# Tasks: reporting-notification-resilience

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато. Зависит от `fix-critical-pipeline-bugs`, `unify-contracts`, `refactor-foundation`.

## 1. Потребители NATS

- [ ] 1.1 `toolkit/pkg/port/nats`: `Handler` возвращает `error`; порт выполняет ack/терминальный ack/`NakWithDelay` по D1; терминальная ошибка — sentinel `nats.ErrTerminal` в toolkit
- [ ] 1.2 Мигратор: `MaxDeliver = 5` для обоих потребителей; `ConsumerMigration.Apply` обновляет конфигурацию существующего потребителя (`UpdateConsumer`)
- [ ] 1.3 reporting consumer: ack/nak-логика удалена, возвращает ошибку; `ErrNotFound` получателя и дубликат — терминальные
- [ ] 1.4 notificationhub consumer: то же; ошибка `SendMessage` — временная (следующий канал решает адаптер)
- [ ] 1.5 Unit-тесты порта (fakerun/NATS-мок): временная ошибка → `NakWithDelay` с ростом задержки; терминальная → ack; исчерпание попыток → ack + error-лог

## 2. Reporting

- [ ] 2.1 Дедуп по `session_id`: LRU (10k) в `ReportingService`; повтор → лог + терминальный ack без задачи; unit-тест на дубль
- [ ] 2.2 `deployment/reporting.yaml`: `nats.max_deliver`, `nats.backoff_base` (если вынесены в конфиг)

## 3. NotificationHub

- [ ] 3.1 `notifier/sink`: адаптер с логированием события; `notifiers.mode` (`live|sink`) и `notifiers.chain` в конфиге; wiring строит цепочку по списку
- [ ] 3.2 `TelegramNotifier`: ленивая инициализация клиента и токена (`sync.Once`); ошибка инициализации = ошибка канала
- [ ] 3.3 `MailNotifier`: тема из события, вложение `text/html; charset=utf-8`, MIME через `mime/multipart` без ручной сборки заголовков; `TitlePrefix` и синонимы — по D6
- [ ] 3.4 `entities.NewUser`: нормализация ключей контактов; отсутствие контакта → warn с `recipient_id` и `kind`, подтверждение
- [ ] 3.5 Unit-тесты: цепочка из конфига (порядок), fallback при ошибке канала, sink, нормализация контактов, письмо (тема, MIME-тип, имя вложения) через `httptest`-нерелевантную проверку байтов

## 4. Тестовый стенд

- [ ] 4.1 `docker-compose.yml`: профиль `l2` задаёт `NOTIFICATIONHUB_NOTIFIERS_MODE=sink`; `notificationhub_app` в l2 не требует `TG_BOT_TOKEN`/`MAIL_PASSWORD`
- [ ] 4.2 `test/l2`: персональные контакты (`nvmaslenko@…`, `164718531`) заменены на `@example.com` / фиктивные id; добавлены ассерты: событие отражено в логах notificationhub (sink), отчёт по `passed-topics` ставит задачу (202)
- [ ] 4.3 CI `setup-environment`: секреты для l2 не обязательны (см. fast-track 4.1)

## 5. Проверка

- [ ] 5.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [ ] 5.2 L2 на профиле `l2`: ни одной реальной отправки (проверка логов sink); `docker compose stop` SMTP-независимо: старт notificationhub без telegram
- [ ] 5.3 Ручная проверка backoff: недоступный канал → рост задержки в логах NATS, после 5 попыток — терминальный ack
