# Design: fix-critical-pipeline-bugs

## Context

Мотивация — в `proposal.md` (Why). Здесь только состояние, которое определяет решения; все утверждения сверены с кодом на `a2da42d`.

- **Доставка `sessions.result`.** question публикует событие в JetStream (`session-consumer`: `AckExplicit`, `MaxDeliver = -1`). `ReportingService.DeliverySessionResult` ставит замыкание-задачу в очередь и сразу возвращает `nil`; порт `reporting/internal/port/nats/consumer.go` после этого вызывает `Ack`. Ошибка задачи уходит в канал ошибок (`errorHandlerStart`, уровень Error); `Nak` выполняется только при остановленном сервисе. Вывод: ошибки задачи не дают повторной доставки — отчёт теряется, а процесс либо продолжает работу, либо падает. Бесконечные повторы (`SendMessage` → `Nak`) возможны только у notificationhub и здесь вне скоупа.
- **auth, `GetLinkedUsers`.** `LEFT JOIN` даёт NULL в колонках ментора, когда у студента нет группы или ментор удалён; скан в `string` завершается ошибкой → `ErrInternal`. gRPC-обработчик читает `Recipient.ID`, не проверяя nil.
- **auth, `mentor-groups`.** HTTP-обработчик не сверяет субъект токена с `{user_id}` — любой ментор читает группы чужого ментора. Хранилище возвращает `ErrNotFound` ментору без групп → 404.
- **reporting, адаптер auth.** `GetUserByID` и `GetGroupTitleByID` разыменовывают пустые `User`/`Group`, не глядя на `Error`; `GetLinkedUsers` читает `Error.Message` напрямую и не различает «нет ментора» и отказ auth.
- **reporting, воркер.** Задача выполняется в горутине без `recover`: паника роняет процесс (в compose — `restart: always`).
- **Генерация swagger auth.** `task swag_gen_auth` падает: swag v1.16.4 не разбирает generic-метод `getUpdatedValue[T]` (`auth/internal/adapter/storage/postgres/storage.go:404`). С `--exclude internal/adapter` выход байт-в-байт совпадает с `api/http/v1/auth/swagger.json`.
- **Единственный потребитель gRPC `GetLinkedUsers` — reporting** (notificationhub его не вызывает).

## Goals / Non-Goals

**Goals:**

- Каждый вход из пула даёт предсказуемый исход: студент без ментора — подтверждение и предупреждение без отчёта; отказ auth — ошибка уровня Error, а не маскировка под норму; паника задачи — запись об ошибке и живой воркер.
- Закрыть IDOR `mentor-groups`, не меняя путь и контракт.
- Сбои CI и мигратора перестают маскироваться успешным кодом завершения.

**Non-Goals** (закреплены за другими change программы):

- backoff, `NakWithDelay`, дедупликация, перенос логики ack/nak в toolkit (`reporting-notification-resilience`).
- статус-коды gRPC, удаление `Error` из proto, путь `mentor-groups` без `{user_id}`, переименование `Recipient` (`unify-contracts`).
- доступ admin к чужим группам и модель прав (`complete-authorization`).
- чистка мёртвых веток (например, `pgx.ErrNoRows` после `Query`) и вынос `ErrReportingServiceStopped` в `entities` (`refactor-foundation`).
- полная актуализация `docs/auth/docs.md` (`rewrite-docs`).

## Decisions

### D1: «Нет ментора» — успешный ответ auth без получателя

Доменный факт, а не ошибка хранилища.

- `entities.LinkedUsers` получает конструктор `NewLinkedUsers(student, recipient *User) (*LinkedUsers, error)`: студент отсутствует → `ErrInvalidParam`; отсутствующий получатель допустим. Поля остаются публичными, как у `entities.User` в том же пакете.
- `postgres.Storage.GetLinkedUsers`: колонки ментора сканируются в типы, допускающие NULL. Нет строки студента → `ErrNotFound` (как сегодня); NULL в `mentor.uid` → получатель `nil`; ошибка скана или разбора → `ErrInternal`. Объект создаётся только через конструктор.
- gRPC-обработчик `GetLinkedUsers`: получатель отсутствует → `Recipient: nil`, `Student` заполнен, `Error` с пустым сообщением. Proto не меняется.
- Удалённый ментор (группа есть, `linked_id` ведёт на несуществующего пользователя) даёт тот же NULL в колонках ментора → тот же исход.
- `GetLinkedUsersCommand` не меняется.

Альтернативы. (а) Возвращать из хранилища `ErrNotFound` для студента без ментора — отвергнуто: хранилище не различит «нет студента» и «нет ментора», auth будет логировать ошибку на каждого студента без ментора. (б) Два запроса вместо `LEFT JOIN` — отвергнуто: лишний round-trip и гонка. (в) Приватные поля и геттеры в стиле `entities.Group` — отвергнуто: разрывает компиляцию хранилища и gRPC-порта на красной фазе, а защищает только от значения, которое хранилище и так не создаёт. (г) Оставить структуру без конструктора — отвергнуто: тип остаётся набором полей, а «получатель может отсутствовать» — договорённостью о nil; конструктор стоит десять строк и держит инвариант в домене.

### D2: Владелец `mentor-groups` проверяется в HTTP-обработчике

- В `Server.GetMentorGroups` после проверки `user_id` из пути: субъект `accessor.Subject(req.Context())` не совпадает с `user_id` → `errors.Wrap(entities.ErrForbidden, …)` → существующий `errProcessing` → 403. Проверка стоит до вызова команды: данные не читаются.
- Отсутствие субъекта в контексте трактуется как несовпадение — отдельной ветки нет: `requireRights` уже гарантировал claims, а пустой `sub` не проходит интроспекцию.
- Сообщение ошибки безличное — не называет ни субъекта, ни запрошенный идентификатор; в лог попадают оба (расследование попыток).

Альтернативы. (а) Проверка в cases, как ownership сессии в question (`enforce-ownership`, D2), — отвергнута: ту же команду `GetMentorGroups` вызывает gRPC-порт по внутреннему обращению reporting, где субъекта-пользователя нет; правилу в cases потребовался бы параметр, который один из двух портов обязан подделать. Правило относится к субъекту HTTP-запроса и живёт в HTTP-порту — так же, как `GetPassedTopics` в reporting. (б) Право в `Route.Rights` — не выражает «владелец», только набор прав. (в) Убрать `{user_id}` из пути (IDOR невозможен по построению) — breaking change для фронта и противоречит утверждённой спеке; запланировано `unify-contracts` (D4, задача 1.6).

### D3: Ментор без групп — пустой список

- `postgres.Storage.GetMentorGroups`: ветка «групп нет → `ErrNotFound`» удаляется; возвращается пустой непустой срез, ошибка `nil`, запрос студентов не выполняется.
- Команда и gRPC-обработчик не меняются: пустой `Groups` без `Error` — штатный ответ. HTTP отдаёт `[]`.

### D4: Адаптер reporting — nil-guard и маппинг ошибок

Доступ к полям ответа — только через сгенерированные геттеры `Get…()`. Контракт auth передаёт причину отказа одним текстом `Error.message`, поэтому:

| Метод адаптера | Ошибка транспорта | `Error` не пуст | Данных нет, `Error` пуст | Данные есть |
|---|---|---|---|---|
| `GetLinkedUsers` | `ErrInternal` | `ErrInternal`, текст в обёртке | `ErrNotFound` | результат |
| `GetUserByID` | `ErrInternal` | `ErrNotFound`, текст в обёртке | `ErrNotFound` | результат |
| `GetGroupTitleByID` | `ErrInternal` | `ErrNotFound`, текст в обёртке | `ErrNotFound` | название |
| `GetMentorGroups` | `ErrInternal` | `ErrInternal`, текст в обёртке | пустой список — успех | результат |

- «Данных нет» для `GetLinkedUsers` — пустой `Student` или `Recipient`.
- Ответ с данными и непустым `Error` контракт auth не допускает; отдельно не разбирается.
- Сопоставления по тексту `Error.message` нет.

Альтернатива: `Error` не пуст → всегда `ErrNotFound` (как в сценарии «Пользователь не найден»). Отвергнута для `GetLinkedUsers`: отказ auth (например, недоступная БД) стал бы предупреждением и штатным подтверждением — авария скрыта.

### D5: Терминальный исход — в cases, по sentinel

- `DeliverySessionResult`: после `GetLinkedUsers` ошибка с `errors.Is(err, entities.ErrNotFound)` → запись Warn с атрибутом `user_id`, задача возвращает `nil` и не попадает в канал ошибок. Отчёт не формируется.
- `GetPassedTopicsByGroups`: то же после `GetUserByID` (атрибут `mentor_id`) — сценарий «Пользователь не найден» требует завершения по правилу терминального исхода.
- `ErrNotFound` от `GetGroupTitleByID` остаётся ошибкой: группа без названия при найденных студенте и менторе — аномалия данных, сценария для неё в спеке нет.
- Текст сообщения — не контракт; контракт — уровень Warn, атрибут с идентификатором и отсутствие записи Error.
- Порт NATS не меняется: подтверждение уже выполняется при `nil` от `DeliverySessionResult`.

### D6: Изоляция воркера — recover вокруг одной задачи

- Новый неэкспортируемый метод `(*ReportingService).runTask(task func() error) error`: паника превращается в ошибку — `errors.Wrapf(entities.ErrInternal, …)` со значением паники и стеком горутины.
- `Worker` вызывает задачу через `runTask`; ошибка уходит в существующий канал ошибок → `errorHandlerStart` → запись Error. Цикл воркера продолжается.

Альтернатива: `defer recover()` на весь `Worker` — отвергнута: после первой паники воркер покидает цикл и больше задачи не получает.

### D7: Шов адаптера для изолированных тестов

`authservice.NewAuthService(port string, opts ...Option)` и `authservice.WithDialOptions(opts ...grpc.DialOption)`: опции пробрасываются в `client.New`. Wiring (`reporting/pkg/application`) не меняется.

Альтернатива: принимать готовый клиент в конструкторе — отвергнута: меняет wiring и теряет проверку пустого адреса.

### D8: CI `.env`

В `.github/actions/setup-environment/action.yml` вторая строка дописывает файл (`>>`), а не перезаписывает.

### D9: Мигратор NATS завершается с кодом 1

В `toolkit/nats/migrations/cmd/main.go` после существующего `slog.Error` веток `up`, `down` и неизвестного режима — `os.Exit(1)`. Ветка `status` не трогается: `checkMigrationStatus` ошибок не возвращает.

Альтернатива: вынести тело `main` в функцию с юнит-тестом — отвергнута: тест потребовал бы мок `nats.JetStreamContext` ради трёх строк и всё равно не проверил бы код выхода.

### D10: Swagger auth — разблокировка генерации

- В `taskfile.yml` задача `swag_gen_auth` получает `--exclude internal/adapter`: в адаптерах auth аннотаций нет, с флагом генерация воспроизводит закоммиченный файл.
- Из аннотации `GetMentorGroups` убирается `@Failure 404` — код недостижим после D3. `task swag_gen_auth` перегенерирует `api/http/v1/auth/swagger.json`: дифф — только ответ 404 у `mentor-groups`.

## Трассировка

Сокращения: `RD` — `specs/report-delivery/spec.md`, `AHA` — `specs/auth-http-access/spec.md`, `PR` — `proposal.md`, раздел What Changes.

| Требование / сценарий | Элементы дизайна |
|---|---|
| RD «Результат сессии без получателя», сценарий «Студент без ментора завершил сессию» | D1 (хранилище, gRPC), D4 (`GetLinkedUsers`), D5 (`DeliverySessionResult`) |
| RD, сценарий «Ментор удалён до обработки события» | D1 (NULL в колонках ментора), D4, D5 |
| RD «Изоляция воркеров от паники», сценарий «Задача паникует» | D6 |
| RD «Ответ auth без данных не приводит к падению», сценарий «Пользователь не найден» | D4 (`GetUserByID`, `GetGroupTitleByID`), D5 (`GetPassedTopicsByGroups`), D7 (проверяемость адаптера) |
| AHA MODIFIED «Авторизация по правам на маршрутах», сценарий «Ментор запрашивает свои группы» | D2 (несовпадения нет — обработчик выполняется) |
| AHA «Владелец запроса групп ментора» | D2 |
| AHA «Пустой список групп не является ошибкой» | D3 (HTTP и gRPC), D10 (документация контракта) |
| PR: CI `.env` | D8 |
| PR: мигратор | D9 |
| PR: обновление затронутой документации | D10, раздел «Документация» |

Требований в спеке на два пункта tooling (`PR`: CI `.env`, мигратор) нет — они трассируются на `proposal.md` и бриф `study_platform-kkk.1` (пункт 4). Предложение закрыть пробел — в отчёте архитектора.

## Границы слоёв

Направление зависимостей не меняется: `entities` ← `cases` ← `ports` / `adapters`; wiring — в `pkg/application`.

| Пакет | Слой | Изменение | Импорты |
|---|---|---|---|
| `auth/internal/entities/linked_users.go` | entities | `NewLinkedUsers` (D1) | только `github.com/pkg/errors` |
| `auth/internal/adapter/storage/postgres/storage.go` | adapter | NULL-скан и конструктор (D1), пустой срез (D3) | `entities`, `cases/common`, `toolkit/pkg/tracer` — как сегодня |
| `auth/internal/port/grpc/private/server.go` | port | `Recipient: nil` (D1) | без новых |
| `auth/internal/port/http/public/server.go` | port | проверка владельца (D2), аннотация (D10) | `toolkit/pkg/accessor` — уже импортирован |
| `reporting/internal/adapter/auth_service/auth.go` | adapter | nil-guard (D4), опции (D7) | добавляется `google.golang.org/grpc` |
| `reporting/internal/cases/reporting_service.go` | cases | терминальный исход (D5), `runTask` (D6) | `entities`, стандартная библиотека |
| `reporting/pkg/application/application.go` | wiring | без изменений | — |
| `toolkit` | — | без изменений | — |

- `cases` обоих сервисов не узнаёт транспорт: auth-commands не меняются, reporting действует по sentinel из своего `entities`.
- Обобщений для двух и более сервисов нет: nil-guard специфичен для единственного потребителя gRPC auth. Новый интерфейс не вводится.

## Доменная модель

- **auth, `LinkedUsers`** — связка «студент → получатель отчёта». Инвариант: студент есть всегда; получатель может отсутствовать (нет группы или ментор удалён). Инвариант держит конструктор; отсутствие получателя — легитимное значение `Recipient == nil`, а не ошибка.
- **auth, `Group`, `User`** — без изменений.
- **reporting, `LinkedMentorAndStudent`** — без изменений: после D4 адаптер возвращает объект только с обоими участниками, отсутствие получателя выражается ошибкой `ErrNotFound`, а не полузаполненной структурой.
- **reporting, решение «подтверждать и не формировать отчёт»** — правило сценария использования, живёт в cases (D5), не в адаптере и не в порту.

## Модель ошибок

Новые sentinel не вводятся.

| Слой | Ошибка | Источник | Транспорт |
|---|---|---|---|
| auth | `ErrInvalidParam` | `NewLinkedUsers` без студента | не покидает хранилище (преобразуется в `ErrInternal`) |
| auth | `ErrNotFound` | `GetLinkedUsers`: нет студента | `Error.message` в gRPC-ответе (контракт не меняется) |
| auth | `ErrInternal` | `GetLinkedUsers`: сбой скана или разбора | `Error.message` в gRPC-ответе |
| auth | `ErrForbidden` | HTTP-обработчик: субъект ≠ `user_id` | 403 через `errProcessing` (существующий маппинг) |
| reporting | `ErrInternal` | адаптер: транспорт, `Error` не пуст (`GetLinkedUsers`, `GetMentorGroups`) | канал ошибок → Error |
| reporting | `ErrNotFound` | адаптер: нет данных (D4) | D5: Warn и подтверждение, кроме `GetGroupTitleByID` |
| reporting | `ErrInternal` | `runTask`: паника | канал ошибок → Error |

- Все обёртки — `github.com/pkg/errors` с сохранением цепочки: `errors.Is` до sentinel доходит, текст `Error.message` от auth сохраняется в обёртке и не проглатывается.
- Терминальный исход — не ошибка: задача возвращает `nil`, спан не помечается ошибкой.

## Швы для тестов

Существующие сигнатуры не меняются, если не указано иное. Скелеты с `panic("not implemented")` нужны только для новых сигнатур D1 и D7. `runTask` (D6) неэкспортируемый — скелет не нужен, тест идёт через публичный API.

**auth**

| Сценарий | Уровень | Шов | Наблюдаемое |
|---|---|---|---|
| Конструктор связки | unit, `auth/internal/entities` | `NewLinkedUsers(student, recipient *User) (*LinkedUsers, error)` | nil-студент → `ErrInvalidParam`; nil-получатель → `Recipient == nil` |
| RD «Студент без ментора», RD «Ментор удалён» — хранилище | L1, `KVS_TEST_L1` | `(*postgres.Storage).GetLinkedUsers(ctx, userID)`; студент без `GroupID`; группа с `linked_id` несуществующего пользователя | `Recipient == nil`, `Student` заполнен, ошибка `nil` |
| AHA «Пустой список» — хранилище | L1 | `(*postgres.Storage).GetMentorGroups(ctx, mentorID)` ментора без групп | непустой срез длины 0, ошибка `nil` |
| RD «Студент без ментора» — gRPC | изолированный, `auth/internal/port/grpc/private` | `private.New(private.WithFactory(port.CommandFactory))`; `(*AuthService).GetLinkedUsers(ctx, *authv1.LinkedID)`; моки `port/testdata`, `entities/testdata` | `Recipient == nil`, `Student` заполнен, сообщение `Error` пусто |
| AHA «Пустой список» — gRPC | изолированный, тот же пакет | `(*AuthService).GetMentorGroups(ctx, *authv1.MentorID)` | `Groups` пуст, `Error` пуст. Обработчик не меняется — тест сразу зелёный и служит подтверждением неизменности |
| AHA «Ментор запрашивает группы другого ментора» | изолированный, `auth/internal/port/http/public` | `public.New(public.WithFactory(port.CommandFactory))`; `(*Server).GetMentorGroups` — вызов через `chi.NewRouter()` с шаблоном `/auth/v1/{user_id}/mentor-groups` (параметр пути читает chi); claims в контексте запроса: `context.WithValue(ctx, accessor.UserClaims, &accessor.Claims{Subject: …})` | 403 с телом `{"status_code":403,…}`; команда не создавалась. Субъект без claims — тоже 403 |
| AHA MODIFIED «Ментор запрашивает свои группы» | изолированный, тот же пакет | субъект = `user_id` | 200, тело — массив |
| AHA «Владелец», AHA «Пустой список» | L2, `test/l2` (`KVS_TEST_L2`) | helpers `question_l2_test.go`: `getJwt`, `createUser`, `createMentorWithReadableName`, `createGroup` | ментор B → группы ментора A: 403; ментор без групп: 200 `[]` |

**reporting**

| Сценарий | Уровень | Шов | Наблюдаемое |
|---|---|---|---|
| RD «Ответ auth без данных» | изолированный, `reporting/internal/adapter/auth_service` | `authservice.NewAuthService(port, authservice.WithDialOptions(…))` (скелет); `grpc/test/bufconn`; fake `authv1.AuthServiceServer` с нужным ответом | по таблице D4: `errors.Is` до sentinel, без паники |
| RD «Студент без ментора», RD «Ментор удалён» — исход | unit, `reporting/internal/cases` | `cases.NewReportingService(…)` с `workersLimit = 1`; моки `cases/testdata`; `MockAuthClient.GetLinkedUsers` → `ErrNotFound`; `DeliverySessionResult` | `nil`; `ReportEvent` не вызван; запись Warn с `user_id`; записей Error нет |
| RD «Пользователь не найден» — исход | unit, тот же пакет | `MockAuthClient.GetUserByID` → `ErrNotFound`; `GetPassedTopicsByGroups` | `nil`; `ReportEvent` не вызван; Warn с `mentor_id`; Error нет |
| RD «Задача паникует» | unit, тот же пакет | `MockAuthClient.GetLinkedUsers` → `panic`; следующая задача — корректная | тест-процесс жив; Error содержит значение паники; следующая задача дошла до `ReportEvent` |

- Лог наблюдается через `slog.SetDefault` с подменённым обработчиком; тесты с подменой не параллелятся.
- Момент завершения задачи без отчёта наблюдается по следующей (маркерной) задаче при одном воркере: канал FIFO.
- Красная фаза сценария паники — падение тест-процесса: до D6 паника в горутине роняет пакет.

| Сценарий | Уровень | Шов | Наблюдаемое |
|---|---|---|---|
| RD «Студент без ментора» — конец в конец | L2, `test/l2` | NATS `TEST_NATS_CONN`; `natsDTO.EventDTO`, `natsDTO.SessionResultDTO` (`toolkit/pkg/broker/nats/dto.go`); поток `session_stream`, потребитель `session-consumer`; студент без группы | `AckFloor` потребителя продвинулась на число событий, redelivery нет; в `report.*` ничего не поступило; `GET /reporting/v1/passed-topics` отвечает |

Внешних эффектов сценарий не создаёт: отчёт не публикуется, письмо не уходит.

**tooling** — юнит-тестов нет, проверка командами в задачах группы 4. Для мигратора тест потребовал бы мок `nats.JetStreamContext` ради трёх строк и всё равно не проверил бы код выхода; шаг CI проверяет сам CI.

## Паттерны

Новых паттернов нет — одобрение владельца не требуется.

| Паттерн | Применение |
|---|---|
| command, factory | auth: `GetLinkedUsersCommand`, `GetMentorGroupsCommand`, `CommandFactory` — без изменений |
| options | reporting: `authservice.Option`, `WithDialOptions` — шов теста D7; тот же приём, что `StorageOption`, `ServerOption`, `CommandFactoryOption` |

ADR не заводится: решений уровня системы нет. Опциональный получатель фиксируется спекой `auth-grpc-contract` (`unify-contracts`), проверка владельца по субъекту снимается вместе с параметром пути там же, терминальные исходы и recover пересматриваются в `reporting-notification-resilience`.

## Документация

| Файл | Действие | Задача |
|---|---|---|
| `api/http/v1/auth/swagger.json` | перегенерация после правки аннотации (D10) | 2.6 |
| `docs/auth/docs.md` | дополнить разделы HTTP API и gRPC API только изменяемыми операциями: `mentor-groups` (владелец, пустой массив вместо 404), `GetLinkedUsers` (получатель может отсутствовать); остальное — `rewrite-docs` | 1.4, 2.7 |
| `taskfile.yml` | `swag_gen_auth` с `--exclude` (D10) | 2.5 |

Не затронуты (сверено): `readme.md` — последовательность и права не меняются; `reporting/docs/case.md` — обработку `sessions.result` не описывает; `AGENTS.md`, `CLAUDE.md` — правила не меняются.

## Risks / Trade-offs

- **`Recipient: nil` на wire** → единственный потребитель учтён в D4; при появлении новых правило закрепляет `auth-grpc-contract`.
- **Отказ auth в `GetUserByID` и `GetGroupTitleByID` неотличим от «не найдено»** (контракт несёт только текст): авария auth выглядит предупреждением → в обоих сценариях вызову предшествует обращение к auth (`GetMentorGroups`, `GetLinkedUsers`), которое при отказе возвращает `ErrInternal` и запись Error; статус-коды — `unify-contracts`.
- **Ментор без групп в `GET /passed-topics`** → отчёт по-прежнему не формируется (`NewPassedTopicsReport` отклоняет пустой список студентов); меняется только текст ошибки в логе. Поведение для клиента не меняется.
- **Подтверждение до выполнения задачи** → отчёт теряется при падении процесса или ошибке задачи. Существующее поведение; повторы и backoff — `reporting-notification-resilience`.
- **Развертывание auth и reporting в любом порядке** → безопасно: новая reporting со старым auth получает `ErrInternal` как сегодня; старая reporting с новым auth — `ErrInternal` («nil users info»), без паники.
- **`recover` глотает и паники скелетов** → после D6 `panic("not implemented")` в задаче не роняет тест-пакет. Остаточные скелеты ловит гейт оркестратора (`grep`).
- **Аннотации в адаптерах auth выпадут из swagger** → их там нет; дрейф генерируемых контрактов ловит CI в `unify-contracts` (D6 того change).

## Migration Plan

Миграций данных и смены контрактов нет. Откат — revert. Для фронта меняются только ответы `mentor-groups`: ментору без групп 404 → 200 `[]`; запрос чужих групп → 403.

## Open Questions

Нет.
