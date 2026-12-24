# Proposal: unify-events

Часть 3 из четырёх, на которые владелец разделил `study_platform-kkk.3` (план разделения — `SPLIT-PLAN.md`, утверждён 2026-12-23; часть 1 — `unify-http-errors`, часть 2 — `unify-auth-grpc` — слиты в `main`). Исходный дизайн на все части — `openspec/changes/unify-contracts/design.md` на ветке `user/nvmaslenko/kkk.3`; номера его решений сохранены (D5, D9), чтобы сверять формулировки, прошедшие критику. Задача части — `study_platform-a5q`.

## Why

Сервисы обмениваются сообщениями через NATS по контракту без версии: живой контракт — один общий DTO (`toolkit/pkg/broker/nats/dto.go:5-47`), рядом четыре мёртвые копии. Отчёт по сессии ключируется текстом вопроса (`question/internal/entities/completed_session_state.go:84-93`, `reporting/internal/entities/session_result.go:20-21`): вопросы с одинаковым текстом склеиваются, порядок вопросов случаен. Отчёты по истёкшим сессиям и по сессиям без единого ответа теряются: истёкшая даёт результат без вопросов и ответов (`completed_session_state.go:57-62`), reporting его отклоняет (`session_result.go:53-59`), а сообщение к этому моменту уже подтверждено (`reporting/internal/port/nats/consumer.go:79-81`). Субъект отчёта содержит ФИО студента — `report.session_result_<ФИО>` (`session_result.go:90-101`). Потребители контракта — четыре сервиса внутри монорепозитория; для фронтенда часть невидима.

## What Changes

- События NATS (**BREAKING** между сервисами, фронтенд не затронут): единый версионированный контракт `toolkit/pkg/events/v1` — конверт `event_type`, `version`, `payload` и три типа: `SessionCompleted`, `ReportReady`, `DynamicRegistrationStarted`. Все издатели и потребители переведены на него; общий DTO без версии и четыре мёртвые копии удаляются. Сообщение старого формата (без `version`) новый потребитель подтверждает с предупреждением и не обрабатывает.
- `SessionCompleted` (subject `sessions.result`): `questions` и `answers` — списки, ключированные `question_id` и упорядоченные по возрастанию числового идентификатора; `status` (`passed | failed | expired`) и `score` вместо `is_expire`, `is_success`, `grade`. Списки заполняются и для истёкшей сессии, и для сессии без единого ответа.
- Домен: `SessionResult` question — `Status`, `Score` и списки вместо `IsSuccess`, `IsExpire`, `Grade`; `SessionResult` reporting — списки по `question_id`, `Status` и `Score` вместо `Resume`; пустой список ответов становится допустимым, пустой список вопросов — нет.
- Reporting: отчёт по сессии строится по спискам события в их порядке, ответ находится по `question_id`, без ответа ставится «Ответ не дан»; отчёты по истёкшей сессии и по сессии без единого ответа формируются и публикуются.
- `ReportReady` (subject `report.<kind>`): `kind`, `format`, `content` строкой и `recipient{id, contacts}` вместо `payload` base64 и ключа `Name`; субъект отчёта по сессии — `report.session_result`, без ФИО. Имя вложения — `<kind>.<format>`, тема письма — значение `kind`.
- notificationhub: потребитель разбирает конверт по `event_type`; `NormalEvent` форму не меняет, `kind` проверяется по локальным константам, имя вложения считает один метод домена.
- auth: издатель кодирует `DynamicRegistrationStarted` контрактом.
- Документация: структура `SessionResult` в `docs/question/docs.md`, диаграмма завершения сессии в `question/docs/DIAGRAMS.md`, ADR контракта событий.

## Capabilities

### New Capabilities

- `event-contract`: версионированный контракт сообщений NATS между сервисами — конверт, полезные нагрузки трёх событий, субъекты и поведение потребителя при нечитаемом событии.

### Modified Capabilities

- `question-http-access`: при смене домена фиксируется прежняя форма результата сессии — `is_success` и `grade` с прежними значениями (новое требование «Форма результата сессии в HTTP»; в части 1 не входило).

## Impact

- Toolkit: новый `toolkit/pkg/events/v1`; удаляется `toolkit/pkg/broker/nats/dto.go` (каталог остаётся из-за `publisher`).
- question: `SessionResult` и `CompletedSessionState` домена, адаптер хранилища (конверт в outbox), HTTP-порт public (`is_success`/`grade` из `Status`/`Score`); удаляется `question/pkg/dto/broker_message.go`.
- reporting: `SessionResult` домена, cases (конструктор результата), потребитель NATS, издатель NATS, HTML-стратегия отчёта по сессии; удаляются `reporting/pkg/dto/session_result_dto.go` и `reporting/pkg/dto/report_event_dto.go`.
- notificationhub: потребитель NATS, `NormalEvent`, оба нотификатора (имя вложения); удаляется `notificationhub/pkg/dto/event_dto.go` — каталог целиком.
- auth: издатель NATS (`auth/internal/adapter/message_broker/nats`).
- Документация: `docs/question/docs.md`, `question/docs/DIAGRAMS.md`, карта кода `.agents/CODE-MAP.md`; новый ADR — `docs/adr/event-contract.md` (в нём — порядок выкладки четырёх сервисов).
- Не меняются: HTTP-контракты и ошибки HTTP (часть 1), gRPC auth (часть 2), CI и `AGENTS.md` (часть 4); субъекты и фильтры стримов NATS, миграций стримов и базы нет; `pkg/application` всех сервисов; правила импортов и `.golangci.yml`; `go.mod` (новых зависимостей нет).
- Фронтенд (отдельный репозиторий): не затронут — ответ сессии в HTTP прежний; меняется только обмен сервисов между собой.
