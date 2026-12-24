# Proposal: resilient-report-delivery

Первый кусок задачи `study_platform-kkk.6` (bd `study_platform-kkk.6.1`): подтверждение после работы, повтор с паузой, предел попыток, дедуп отчётов. Остаток `kkk.6` — тема письма, MIME, нормализация контактов, sink-режим, ленивый Telegram — отдельный change; исходный план остатка лежит в `openspec/changes/reporting-notification-resilience/` и актуализируется этим change (задача 5.2 `tasks.md`).

## Why

Reporting подтверждает событие `sessions.result` в момент постановки задачи во внутреннюю очередь в памяти: `DeliverySessionResult` возвращает `nil`, потребитель делает `Ack` (`reporting/internal/port/nats/consumer.go:55-71`), а работа — два синхронных вызова auth, сборка отчёта, публикация — идёт позже (`reporting/internal/cases/reporting_service.go:261-338`, постановка в очередь — `:330`). Любая ошибка после подтверждения теряет отчёт: auth ещё не готов при старте (`docker-compose.yml:186-194` — reporting не ждёт auth), auth недоступен, публикация не удалась. Потребители настроены с `MaxDeliver = -1` и без пауз (`toolkit/nats/migrations/cmd/main.go:150,176`): notificationhub подтверждает после работы, но при сбое пересдаёт бесконечно и сразу (`notificationhub/internal/port/nats/consumer.go:62-69`). С этим связаны баги `study_platform-50a.7` и `study_platform-50a.10`.

## What Changes

- Порт NATS (`toolkit/pkg/port/nats`): обработчик возвращает исход, подтверждает порт — после работы, а не при приёме. Временная ошибка — повторная доставка с растущей паузой, не более 5 попыток; после пятой неудачи — подтверждение с записью ошибки в журнал. Окончательная ошибка — подтверждение без повторной доставки, с записью ошибки.
- Reporting: обработка `sessions.result` выполняется синхронно в обработчике сообщения; очередь и воркеры остаются только пути HTTP (их остановку закрывает `study_platform-50a.6`, уже в `main`). Ошибки делятся на окончательные (`ErrNotFound`, `ErrInvalidParam` — студент или группа не найдены, событие невалидно по домену, `InvalidArgument` от auth) и временные (все остальные, включая недоступность auth и неудачную публикацию).
- Дедуп: отчёт по сессии публикуется с ключом сообщения (`Nats-Msg-Id`), у `report_stream` задаётся окно дедупа 15 минут. Повторная обработка того же события не даёт второго отчёта. Полезная нагрузка события не меняется — идентификатор сессии не нужен, ключ строится из метаданных сообщения-источника.
- Notificationhub: тот же механизм порта — подтверждение после отправки, те же паузы и предел; ошибка отправки — временная.
- Миграции NATS (`toolkit/nats/migrations`): `MaxDeliver = 6`, `AckWait = 30s` для `session-consumer` и `report-consumer`, окно дедупа `report_stream`; мигратор обновляет конфигурацию существующего потребителя (сегодня — только создаёт, `migrations.go:156-158`).
- Документация: ADR доставки отчётов, правка `docs/adr/event-contract.md` (порядок запуска «auth готов → остальные» перестаёт быть условием сохранности отчётов), Purpose спеки `report-delivery`.
- Не меняется: контракт событий (полей и версии), HTTP-контракты, порядок запуска в compose, `go.mod`, база данных.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `report-delivery`: подтверждение после обработки и независимость от готовности auth; повторная доставка с паузой и пределом попыток; окончательные исходы; один отчёт на сообщение; те же гарантии у потребителя notificationhub; паника при обработке события.

## Impact

- Toolkit: `toolkit/pkg/port/nats` (обработчик возвращает ошибку, подтверждение и повторы в порте), `toolkit/pkg/broker/nats/publisher` (ключ сообщения при публикации), `toolkit/nats/migrations` (конфигурация потребителей и стрима, обновление существующего потребителя, конфигурация переносится из `cmd/main.go` в пакет).
- reporting: `internal/entities` (ключ публикации у события), `internal/cases` (синхронная обработка события), `internal/port` и `internal/port/nats` (обработчик возвращает исход, классификация ошибок), `internal/adapter/message_broker/nats` (ключ уходит издателю), `pkg/application` (пакет выборки).
- notificationhub: `internal/port/nats` (обработчик возвращает исход), `pkg/application` (пакет выборки).
- NATS: конфигурация существующих потребителей и стрима меняется мигратором при следующем `up`; новые стримы, субъекты и потребители не появляются.
- Документация: `docs/adr/report-delivery.md` (новый), `docs/adr/event-contract.md`, `openspec/specs/report-delivery/spec.md` (Purpose), `openspec/changes/reporting-notification-resilience/` (убирается поглощённое).
- Не меняются: `toolkit/pkg/events/v1`, сервисы auth и question, HTTP-контракты, `docker-compose.yml`, `.golangci.yml`, `go.mod` (новых зависимостей и паттернов нет).
