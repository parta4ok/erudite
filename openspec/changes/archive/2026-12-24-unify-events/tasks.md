# Tasks: unify-events

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

Одна задача — один запуск инженера: тесты (red) и реализация (green) в одном запуске (`agent-workflow`, «Тесты раньше кода»). На выходе — зелёные локальные гейты, обновлённые md-файлы задачи и отчёт в bd (≤ 15 строк: сделано, «сценарий → тест», не сделано). Каждая задача — самостоятельный бриф: результат, что сделать, тесты, критерий готовности. Ссылки `D…` — решения `design.md`; `EC`, `QHA` — дельты спек (обозначения раздела «Трассировка»); швы — раздел «Швы для тестов».

Порядок групп: 1 → {2, 3, 4} → 5 → 6 → 7. Группы 2–4 независимы по файлам и после 1 идут в любом порядке, в том числе параллельными полосами; 5 — после 2–4 (снимает последние зависимости от `toolkit/pkg/broker/nats/dto.go`); 6 — после 2–5; 7 — последней. Ориентир на запуск — до 4M токенов; 2.1 и 3.1 — крупнейшие задачи: каждая объединяет домен со всеми, кто читает его поля.

Гейты на выходе из задачи: `go build ./...`, `go vet ./...`, `go vet -tags=KVS_TEST_L1,KVS_TEST_L2 ./...`, unit-тесты, `task lint`; L1 — `GOFLAGS=-count=1 task l1_test` (стенд `l1`). L2-тестов (тег `KVS_TEST_L2`) часть не добавляет: новые случаи доставки на стенде с живым notificationhub означают реальные отправки; идущие через события существующие сценарии остаются зелёными (7.1).

Два регрессионных теста части 1 лежат на коде, который эта часть переписывает: `TestGetAllCompletedUserSessions_DanglingAnswer` (`question/internal/port/http/public/completed_sessions_test.go:87`) не правится и остаётся зелёным (2.1); `TestSendEvent_NoRegistrationSecretsInLog` (`auth/internal/adapter/message_broker/nats/publisher_test.go:32`) переписывается на контракт в том же запуске, что издатель, с сохранением ассертов журнала (5.1).

Замечания вне спеки change в задачи не попадают — они в эпике багов `study_platform-50a`, включая `study_platform-50a.6` (дренаж очереди задач reporting при `Stop()`) и `study_platform-50a.7` (consumer читает стрим до готовности auth).

Нумерация исходного перечня (`unify-contracts/tasks.md`): 1.5–1.6 → 1.1; 6.1–6.2 → 2.1; 6.3–6.4 (без издателя) → 3.1; 6.5–6.6 → 4.1; 6.8 и издатель из 6.4 → 5.1; 6.7 (тест издателя auth) → 5.1; 8.2 (только `docs/question/docs.md`), 8.8 и карта кода → 6.1; 8.6 → 6.2; 9.1–9.3 → 7.1.

## 1. Toolkit — контракт событий

- [x] 1.1 (engineer) `toolkit/pkg/events/v1` — пакет контракта: конверт, три типа, кодирование, ошибки (D5, пункты 1–3)
  - Результат: единственное место, где описан межсервисный контракт. Сервисы пакет в этой задаче не используют — только пакет и его тесты.
  - Сделать: `Version`, `Envelope{event_type, version, payload}`, `NewEnvelope(eventType, payload)`, `Marshal`, `Unmarshal`, типы `SessionCompleted` (`questions[]{question_id, subject}`, `answers[]{question_id, selections}`, `status`, `score`), `ReportReady`, `DynamicRegistrationStarted`, константы `event_type` и субъектов (`sessions.result`, `report.<kind>`, `report.short_password`), sentinel-ошибки `ErrMalformed`, `ErrUnsupportedVersion`, `ErrEventTypeMismatch`. В `Unmarshal`: разбор JSON → версия → обязательные поля; `version` в набор `ErrMalformed` не входит; поля `occurred_at` нет. Ошибки пакета не несут тело сообщения и его фрагменты.
  - Тесты (red, изолированные) — EC «Единый версионированный контракт»: «Событие читается по контракту», «Строка outbox без версии», «Битое событие» на уровне пакета: round-trip трёх типов, порядок списков сохраняется (EC «Порядок списков события»: «Порядок вопросов»); чужая и отсутствующая `version` → `ErrUnsupportedVersion`, в том числе когда остальных полей конверта нет; битый JSON, отсутствующие `event_type` или `payload`, значение вне перечисления → `ErrMalformed`; несоответствие `event_type` методу → `ErrEventTypeMismatch`; текст ошибок не содержит тело и его фрагменты.
  - Не трогать: `toolkit/pkg/broker/nats` — удаляется в 5.1; `.agents/CODE-MAP.md` — карта обновляется один раз в 6.1.
  - Критерий готовности: тесты зелёные; `go build ./... && go vet ./... && go test ./toolkit/... && task lint` — зелёные; `grep -rn 'occurred_at' --include='*.go' toolkit/pkg/events` — пусто.

## 2. question — результат сессии

- [x] 2.1 (engineer) Домен, хранение и HTTP: результат сессии — статус, баллы и списки (D5, пункты 3–5)
  - Результат: сессия даёт `SessionResult{Status, Score, Questions, Answers}`; в outbox лежит конверт `SessionCompleted`; ответ сессии в HTTP прежний.
  - Домен (`question/internal/entities`): `SessionResult` — `Status` (`passed | failed | expired`), `Score`, `Questions{QuestionID, Subject}`, `Answers{QuestionID, Selections}`, метод `GradeText()` (`"%.2f percents"`, `"session expired"`) — вместо `IsSuccess`, `IsExpire`, `Grade` и map с текстовым ключом. `CompletedSessionState` считает статус (`expired`; иначе `passed` при `Score ≥ DefaultBorderResult`) и `Score` (для `expired` — 0), заполняет списки и сортирует по числовому `question_id` (не разбирающийся как число — нуль). Ответ на вопрос вне сессии: для неистёкшей сессии — `ErrInvalidParam`, для истёкшей — не ошибка и в `Answers` не попадает.
  - Хранение (`storage.go:286-287`, `:894-938`): `is_passed = (status == passed)`, `comment` — `GradeText()`; `NewEnvelope(SessionCompletedEventType, payload)` → `Marshal` → `kvs.outbox.payload`; метка `SessionResultEvent` не меняется; миграций нет.
  - HTTP (`question/internal/port/http/public/server.go:324-326`, `:466-468`): `is_success = (status == passed)`, `grade` — `GradeText()`; `buildAnswersList` (`:480-503`) без изменений.
  - Тесты (red): домен — EC «Событие завершения сессии»: «Одинаковые тексты вопросов», «Просроченная сессия», «Сессия без единого ответа», «Ответ на вопрос вне сессии»; «Порядок списков события»: «Порядок вопросов». HTTP — QHA «Форма результата сессии в HTTP»: «Сданная сессия», «Истёкшая сессия». L1 outbox — `StoreSession` завершённой сессии → `kvs.outbox.payload` читается контрактом, метка `SessionResultEvent`. L1 `question/internal/adapter/message_broker/nats/publisher_test.go` (`:16,53,74`) переписывается на `events/v1` — издатель публикует байты как есть и не меняется.
  - Перенести на новые поля существующие тесты: `question/internal/entities/completed_session_state_test.go:98-99,127-128,157-158`, `question/internal/entities/session_test.go:174`, `question/internal/cases/session_service_base_test.go:417,430,492`.
  - Регрессия части 1: `TestGetAllCompletedUserSessions_DanglingAnswer` и `TestGetAllCompletedUserSessions_RegularSessions` (`completed_sessions_test.go:87,:159`) не правятся и остаются зелёными.
  - Критерий готовности: перечисленные тесты зелёные, L1 — на стенде `l1`; гейты — зелёные. Отдельного поиска старых полей `IsSuccess`, `IsExpire`, `Grade` нет — оставшиеся использования ловит компилятор.

## 3. reporting — отчёт по сессии

- [x] 3.1 (engineer) Потребитель, домен и отчёт по спискам (D5, пункты 6–7)
  - Результат: consumer читает конверт `SessionCompleted`; отчёт строится по спискам события; отчёты по истёкшей сессии и по сессии без единого ответа формируются.
  - Домен (`reporting/internal/entities/session_result.go`): списки `Questions{QuestionID, Subject}`, `Answers{QuestionID, Selections}` вместо map с текстовым ключом; `Status`, `Score` вместо `IsExpire`, `IsSuccess`, `Resume`; `NewSessionResult` допускает пустой `Answers`, отклоняет пустой `Questions` и `status` вне перечисления; `SetMessageType()` ставит `report.session_result` без ФИО, `Kind()` остаётся `report.<kind>`.
  - Cases (`reporting_service.go:258-268`): вызов `NewSessionResult` под новую сигнатуру. HTML (`session_result_to_html_strategy.go:65-104`): по списку `Questions` в порядке события, ответ ищется по `question_id`, без ответа — «Ответ не дан»; статус, цвет и резюме — из `Status`/`Score`.
  - Consumer (`reporting/internal/port/nats/consumer.go`): `Unmarshal` → `SessionCompleted()`; ошибка контракта → подтверждение без повторной доставки (предупреждение для `ErrUnsupportedVersion`, ошибка для `ErrMalformed` и `ErrEventTypeMismatch`); константа `SessionResultEvent` (`:18`) удалена; в журнале субъект и причина, без тела сообщения.
  - Тесты (red): домен; HTML — EC «Отчёт по сессии строится по спискам события»: «Вопрос без ответа», «Отчёт по истёкшей сессии»; cases — те же два сценария «публикуется событие готовости отчёта» (пустой `Answers` и `expired` → `ReportEvent` один раз, `Kind()` — `report.session_result`); consumer — EC «Единый версионированный контракт»: «Событие читается по контракту», «Строка outbox без версии», «Битое событие» изолированно (мок `port.Service`) и на L1 (реальный pull-потребитель: повторной доставки нет), журнал без тела при ошибке контракта.
  - Перенести на новый конструктор: `reporting/internal/cases/reporting_service_delivery_test.go:136-138`.
  - Не трогать: издатель reporting (`reporting/internal/adapter/message_broker/nats`) — 5.1.
  - Критерий готовности: тесты зелёные, L1 — на стенде `l1`; `go build ./... && go vet ./... && go test ./reporting/... && task lint` — зелёные; `grep -n 'SessionResultEvent\|broker/nats"' reporting/internal/port/nats/consumer.go` — пусто.

## 4. notificationhub — уведомления

- [x] 4.1 (engineer) Потребитель и имя вложения (D5, пункт 8)
  - Результат: hub читает конверты `ReportReady` и `DynamicRegistrationStarted`; имя вложения считает один метод домена.
  - Домен (`notificationhub/internal/entities`): константы `ReportFinishedSession` — `session_result`, `ReportPassedTopics` — `passed_topics`, `ReportShortPassword` — `report.short_password` (`message.go:3-7`); `NewNormalEvent` проверяет `kind` по локальным константам вместо префиксов (`normal_event.go:26-28`) — `events/v1` не импортируется (depguard); `(*NormalEvent).FileName()` — `<kind>.<format>`, в интерфейсе `Event` (`message.go:12-17`).
  - Нотификаторы: имя вложения — `FileName()` (`base/notifier.go:163`, `telegram/notifier.go:72`); `contacts`, MIME-тип и тема без изменений.
  - Consumer (`notificationhub/internal/port/nats/consumer.go`): `Unmarshal` → по `event_type`: `ReportReady` → `kind`, `format`, `content` → `Payload` байтами; `DynamicRegistrationStarted` → `report.short_password`, `text`; ошибка контракта → подтверждение без повторной доставки (предупреждение для `ErrUnsupportedVersion`, ошибка для остальных); константа `SessionResultEvent` (`:17`) удалена; в журнале субъект и причина, без тела сообщения.
  - Тесты (red): consumer с моком `MessageService` — EC «Событие готовности отчёта»: «Уведомление по контакту»; «Событие динамической регистрации»: «Текстовое уведомление»; «Единый версионированный контракт»: «Событие читается по контракту» и «Строка outbox без версии» — для hub это сообщение старого формата без `version` (без `version` и чужая `version` → подтверждение с предупреждением, сервис не вызан), «Битое событие» (подтверждение с ошибкой, сервис не вызан); журнал без тела. Домен — `NewNormalEvent` и `FileName()`. Письмо — внутренний тест пакета `base` для `createEmailWithAttachment` (`base/notifier.go:136`): имя вложения `session_result.html`, байты равны `content`, тема — `Kind()` (EC «Тема письма»); Telegram — только через `FileName()`.
  - Критерий готовности: тесты зелёные; `go build ./... && go vet ./... && go test ./notificationhub/... && task lint` — зелёные; `grep -n 'SessionResultEvent\|HasPrefix' notificationhub/internal/port/nats/consumer.go notificationhub/internal/entities/normal_event.go` — пусто.

## 5. Издатели и удаление общего DTO

- [x] 5.1 (engineer) Издатели на контракте, чистка дублей (D5, пункты 9–10)
  - Результат: оба издателя кодируют `events/v1`; общий DTO без версии и четыре мёртвые копии удалены.
  - Издатель reporting (`reporting/internal/adapter/message_broker/nats/publisher.go`): `ReportReady{kind, format: html, content, recipient{id, contacts}}`; `kind` — `event.Kind()` без префикса `report.`; субъект `report.<kind>`; `contacts` как хранятся; журнал — только `kind`. Издатель auth (`auth/internal/adapter/message_broker/nats/publisher.go:37-42`): `DynamicRegistrationStarted{content, recipient}`; журнал не меняется (`:44`).
  - Шов: адаптеры принимают интерфейс `{Publish(ctx, subject, []byte) error}` вместо `*publisher.Publisher` — эквивалентная замена.
  - Удалить: `toolkit/pkg/broker/nats/dto.go`; `question/pkg/dto/broker_message.go`; `reporting/pkg/dto/session_result_dto.go`; `reporting/pkg/dto/report_event_dto.go`; `notificationhub/pkg/dto/event_dto.go` (каталог — целиком).
  - Тесты (red): издатель reporting — EC «Событие готовности отчёта»: «Субъект отчёта по сессии» (субъект `report.session_result`, `kind = session_result`, без персональных данных в субъекте), журнал без `content`; издатель auth — «Событие динамической регистрации»: «Код регистрации доставляется». `TestSendEvent_NoRegistrationSecretsInLog` (`publisher_test.go:32`) переписывается: разбор сообщения (`:96-103`) — `Unmarshal` + `DynamicRegistrationStarted()`, ассерты журнала (`:105-111`) — код регистрации (вместе с base64-формой) и контакты отсутствуют — сохраняются без смягчения.
  - Критерий готовности: тесты зелёные, L1 — на стенде `l1`; `go build ./... && go vet ./... && go test ./... && task lint` — зелёные; `test ! -e toolkit/pkg/broker/nats/dto.go && test ! -d notificationhub/pkg/dto`; `git grep -n -e 'toolkit/pkg/broker/nats"' -e 'natsDTO' -e 'EventDTO' -e 'SessionResultPayloadDTO' -- '*.go'` — пусто; `git grep -n 'SessionResultDTO' -- '*.go'` — только HTTP-тип `question/pkg/dto/session_dto.go` и его использование; `git grep -n 'SessionResultEvent' -- '*.go'` — вне `question/` пусто (EC «Единый версионированный контракт»: «Дубликаты отсутствуют»).

## 6. Документация

- [x] 6.1 (engineer) Документация результата сессии и карта кода (D9)
  - `docs/question/docs.md:267-275` — структура `SessionResult`: `Status`, `Score`, списки вместо `IsExpire`, `IsSuccess`, `Grade` и map с текстовым ключом.
  - `question/docs/DIAGRAMS.md:134-137` — результат завершения сессии `SessionResult{Status, Score}`.
  - `.agents/CODE-MAP.md` (не больше 30 строк): `events` (+`v1`) — в общих пакетах `toolkit` (`:15`); контракт событий NATS — в «Контракты» (`:20`); `broker/nats` (`publisher`, `connopt`) и `<svc>/pkg/dto` — по факту после 5.1.
  - Сверка утверждений о событиях и результате сессии в `readme.md`, `docs/`, `question/docs/`, `reporting/docs/`; диаграммы hub не правятся (Non-Goals).
  - Критерий готовности: `git grep -n -w -e 'session_result_' -e 'IsExpire' -e 'is_expire' -- '*.md' ':!openspec/*' ':!.agents/*' ':!docs/notificationhub/*' ':!notificationhub/docs/*' ':!docs/adr/*'` — пусто; `wc -l .agents/CODE-MAP.md` — не больше 30; каждое утверждение подтверждается кодом или командой.
- [x] 6.2 (architect) `docs/adr/event-contract.md`
  - Контекст, решение, последствия: версионированный конверт и где живут типы событий; смена версии — все участники одним релизом при пустых outbox и стримах; расхождение метки `SessionResultEvent` и `event_type` `SessionCompleted`; ошибки пакета — не словарь домена; журнал без тела сообщения.
  - Порядок остановки, запуска и отката и проверка очереди задач reporting — из раздела «Выкладка» `design.md`; других мест, где живёт порядок, нет.
  - Критерий готовности: файл существует, разделы соответствуют D5 и «Выкладке».

## 7. Проверка

- [x] 7.1 (orchestrator) Гейты и стенд
  - Локально: `go build ./... && go vet ./... && go vet -tags=KVS_TEST_L1,KVS_TEST_L2 ./... && task lint && go test ./... && go test -race -tags=KVS_TEST_CONCURRENT ./...` — зелёные; `GOFLAGS=-count=1 task l1_test` — зелёный; `grep -rn 'panic("not implemented")' --include="*.go" --exclude="*_test.go" .` — пусто; `openspec validate unify-events --strict` — зелёный.
  - Стенд: новые L2-сценарии не добавляются; идущие через события существующие остаются зелёными — `TestCompleteSession`, `TestCompleteSessionTwiceFailure`, `TestCompleteStudentWorkflowWithLinkedID`, `TestCompleteStudentWorkflowWithTelegramLinkedID`, `TestCompleteSessionWithExpiredTime`, `TestMentorGetPassedTopicsReport` (`test/l2/question_l2_test.go`).
  - Вне стенда — по отчётам инженеров «сценарий → тест»: чужая `version` и сообщение без `version` (1.1, 3.1, 4.1), два вопроса с одинаковым текстом, сессия без ответов, истёкшая сессия (2.1, 3.1), ответ на вопрос вне сессии (2.1), форма отчёта и вложения (3.1, 4.1, 5.1), журнал без тела (1.1, 3.1, 4.1, 5.1).
  - Критерий готовности: каждый сценарий двух дельт закрыт тестом, перечень проверенного не на стенде записан в bd; замеченные расхождения — задачами инженеру; job `test-l2` в CI зелёный.

## Workflow follow-up

- Выкладка — одним релизом question, reporting, notificationhub и auth; порядок остановки, запуска и отката — ADR `docs/adr/event-contract.md` (задача 6.2), источник — раздел «Выкладка» в `design.md`.
- Для фронтенда ничего не меняется: ответ сессии в HTTP прежний (`is_success`, `grade`); «Контрактный диф для фронтенда» части 1 не пополняется.
- Соседние changes (правки в их артефактах — вне этого change): `question-session-domain/tasks.md` задача 2.2 — пометка «частично сделано kkk.3» (`Status`, `Score` и списки уже в домене); `reporting-notification-resilience` — `title`, MIME-тип и нормализация ключей строятся на форме D5.
- Заархивировать change после merge.
