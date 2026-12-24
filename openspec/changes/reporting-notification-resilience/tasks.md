# Tasks: reporting-notification-resilience

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато. Зависит от `fix-critical-pipeline-bugs`, `unify-contracts`, `refactor-foundation`.

Задачи 1.1–1.5, 2.1–2.2 и 5.3 (ручная проверка backoff) сняты — подтверждение после работы, повторы с паузой, окончательные исходы события и защита от повтора отчёта закрыты change `resilient-report-delivery` (`../resilient-report-delivery/tasks.md`); нумерация оставшихся задач не переносится, чтобы ссылки в bd не ломались.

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
