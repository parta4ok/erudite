# Design: fix-critical-pipeline-bugs

## Context

Мотивация — в `proposal.md` (Why). Здесь только состояние, которое определяет решения; все утверждения сверены с кодом на `a2da42d`.

- **Доставка `sessions.result`.** question публикует событие в JetStream (`session-consumer`: `AckExplicit`, `MaxDeliver = -1`). `ReportingService.DeliverySessionResult` ставит замыкание-задачу в очередь и сразу возвращает `nil`; порт `reporting/internal/port/nats/consumer.go` после этого вызывает `Ack`. Ошибка задачи уходит в канал ошибок (`errorHandlerStart`, уровень Error); `Nak` выполняется только при остановленном сервисе. Вывод: ошибки задачи не дают повторной доставки — отчёт теряется, а процесс либо продолжает работу, либо падает. Бесконечные повторы (`SendMessage` → `Nak`) возможны только у notificationhub и здесь вне скоупа.
- **auth, `GetLinkedUsers`.** `LEFT JOIN` даёт NULL в колонках ментора, когда у студента нет группы или ментор удалён; скан в `string` завершается ошибкой → `ErrInternal`. gRPC-обработчик читает `Recipient.ID`, не проверяя nil.
- **auth, `mentor-groups`.** HTTP-обработчик не сверяет субъект токена с `{user_id}` — любой ментор читает группы чужого ментора. Хранилище возвращает `ErrNotFound` ментору без групп → 404.
- **reporting, адаптер auth.** `GetUserByID` и `GetGroupTitleByID` не смотрят `Error`: `GetUserByID` разыменовывает пустой `User` (`user.User.Id`) — паника; `GetGroupTitleByID` читает пустой `Group` через nil-безопасный `GetName()` и возвращает пустой результат как успех — `("", nil)`. `GetLinkedUsers` читает `Error.Message` напрямую и не различает «нет ментора» и отказ auth. Обработчик auth собирает `ErrInvalidParam`, `ErrNotFound` и `ErrInternal` в один текст `Error.message` — класс отказа по контракту не различим.
- **reporting, воркер.** Задача выполняется в горутине без `recover`: паника роняет процесс (в compose — `restart: always`).
- **Генерация swagger auth.** `task swag_gen_auth` падает: swag v1.16.4 не разбирает generic-метод `getUpdatedValue[T]` (`auth/internal/adapter/storage/postgres/storage.go:404`). С `--exclude internal/adapter` выход байт-в-байт совпадает с `api/http/v1/auth/swagger.json`.
- **Единственный потребитель gRPC `GetLinkedUsers` — reporting** (notificationhub его не вызывает).

## Goals / Non-Goals

**Goals:**

- Каждый вход из пула даёт предсказуемый исход: студент без ментора — подтверждение и предупреждение без отчёта; отказ auth — ошибка уровня Error, а не маскировка под норму; паника задачи — запись об ошибке и живой воркер.
- Закрыть IDOR `mentor-groups`, не меняя путь и контракт.
- Сбои CI и мигратора перестают маскироваться успешным кодом завершения.

**Non-Goals** (закреплены за другими change программы):

- потеря отчёта при ошибке задачи и при падении после подтверждения, backoff, `NakWithDelay`, дедупликация, перенос логики ack/nak в toolkit (`reporting-notification-resilience`).
- статус-коды gRPC, удаление `Error` из proto, путь `mentor-groups` без `{user_id}`, переименование `Recipient` (`unify-contracts`).
- доступ admin к чужим группам и модель прав (`complete-authorization`).
- чистка мёртвых веток (например, `pgx.ErrNoRows` после `Query`) и вынос `ErrReportingServiceStopped` в `entities` (`refactor-foundation`).
- полная актуализация `docs/auth/docs.md` (`rewrite-docs`).

## Decisions

### D1: «Нет ментора» — успешный ответ auth без получателя

Доменный факт, а не ошибка хранилища.

- `entities.LinkedUsers`: код не меняется, добавляется комментарий к полю `Recipient` — `nil` означает, что у студента нет ментора.
- `postgres.Storage.GetLinkedUsers`: колонки ментора сканируются в типы, допускающие NULL. Нет строки студента → `ErrNotFound` (как сегодня); NULL в `mentor.uid` → получатель `nil`; ошибка скана или разбора → `ErrInternal`. Объект собирается литералом, как сегодня.
- gRPC-обработчик `GetLinkedUsers`: получатель отсутствует → `Recipient: nil`, `Student` заполнен, `Error` с пустым сообщением. Proto не меняется.
- Удалённый ментор (группа есть, `linked_id` ведёт на несуществующего пользователя) даёт тот же NULL в колонках ментора → тот же исход.
- `GetLinkedUsersCommand` не меняется.

Альтернативы. (а) Возвращать из хранилища `ErrNotFound` для студента без ментора — отвергнуто: хранилище не различит «нет студента» и «нет ментора», auth будет логировать ошибку на каждого студента без ментора. (б) Два запроса вместо `LEFT JOIN` — отвергнуто: лишний round-trip и гонка. (в) Приватные поля и геттеры в стиле `entities.Group` — отвергнуто: разрывает компиляцию хранилища и gRPC-порта на красной фазе. (г) Конструктор `NewLinkedUsers` с инвариантом «студент есть всегда» — отвергнут по критике раунда 1: единственная его ошибка недостижима — хранилище создаёт студента после успешного скана строки, поэтому проверка дала бы ветку без потребителя, преобразование ошибки в хранилище и тест на недостижимый случай.

### D2: Владелец `mentor-groups` проверяется в HTTP-обработчике

- В `Server.GetMentorGroups` после проверки `user_id` из пути: субъект `accessor.Subject(req.Context())` не совпадает с `user_id` → `errors.Wrap(entities.ErrForbidden, …)` → существующий `errProcessing` → 403. Проверка стоит до вызова команды: данные не читаются.
- Отсутствие субъекта в контексте трактуется как несовпадение — отдельной ветки нет: `requireRights` уже гарантировал claims, а пустой `sub` не проходит интроспекцию.
- Сообщение ошибки безличное — не называет ни субъекта, ни запрошенный идентификатор; в лог попадают оба (расследование попыток).

Альтернативы. (а) Проверка в cases, как ownership сессии в question (`enforce-ownership`, D2), — отвергнута: ту же команду `GetMentorGroups` вызывает gRPC-порт по внутреннему обращению reporting, где субъекта-пользователя нет; правилу в cases потребовался бы параметр, который один из двух портов обязан подделать. Правило относится к субъекту HTTP-запроса и живёт в HTTP-порту — так же, как `GetPassedTopics` в reporting. (б) Право в `Route.Rights` — не выражает «владелец», только набор прав. (в) Убрать `{user_id}` из пути (IDOR невозможен по построению) — breaking change для фронта и противоречит утверждённой спеке; запланировано `unify-contracts` (D4, задача 1.6).

### D3: Ментор без групп — пустой список

- `postgres.Storage.GetMentorGroups`: ветка «групп нет → `ErrNotFound`» удаляется; возвращается пустой непустой срез, ошибка `nil`, запрос студентов не выполняется.
- Команда и gRPC-обработчик не меняются: пустой `Groups` без `Error` — штатный ответ. HTTP отдаёт `[]`.

### D4: Адаптер reporting — nil-guard и единое правило ошибок

Доступ к полям ответа — только через сгенерированные геттеры `Get…()`. Контракт auth передаёт причину отказа одним текстом `Error.message`, различить «не найдено» и сбой нельзя, поэтому правило одно для всех четырёх методов, проверки идут по порядку:

1. Ошибка транспорта → `ErrInternal`.
2. `Error` не пуст → `ErrInternal`, текст — в обёртке.
3. Данных нет при пустом `Error` → `ErrNotFound`.
4. Иначе — результат.

| Метод | «Данных нет» (шаг 3) |
|---|---|
| `GetLinkedUsers` | пустой `Student` или `Recipient` |
| `GetUserByID` | пустой `User` |
| `GetGroupTitleByID` | пустой `Group` |
| `GetMentorGroups` | неприменимо: пустой список — успех |

- Для `GetLinkedUsers` пустой `Recipient` при пустом `Error` — штатный исход: адаптер возвращает `ErrNotFound` без записи Error и без `SetError`; предупреждение пишет только cases (D5) — одна запись на событие.
- Шаг 3 для ответов, которых auth не даёт (пустой `Student`; пустые `User` и `Group` при пустом `Error`), — защита контракта: исключает разыменование пустого сообщения, если auth ответит иначе. Тестом не покрывается.
- Ответ с данными и непустым `Error` контракт auth не допускает; отдельно не разбирается.
- Сопоставления по тексту `Error.message` нет.

Ответы auth, достижимые после D1 (сверены с `auth/internal/port/grpc/private/server.go`); только они — предмет тестов:

| Метод | Успех | Ответ с `Error` | Ответ без данных при пустом `Error` |
|---|---|---|---|
| `GetLinkedUsers` | студент и получатель | данных нет, `Error` непуст | `Recipient` пуст (D1) |
| `GetUserByID` | пользователь | `User` пуст, `Error` непуст | — |
| `GetGroupTitleByID` | группа | `Group` пуст, `Error` непуст | — |
| `GetMentorGroups` | список, в том числе пустой | `Error` непуст | — |

`GetMentorGroups` правилу уже соответствует и не меняется.

Альтернатива: `Error` не пуст → `ErrInternal` в `GetLinkedUsers`, но `ErrNotFound` в `GetUserByID` и `GetGroupTitleByID` (буквальное прочтение сценария «Пользователь не найден»). Отвергнута по критике раунда 1: один и тот же класс ответа давал бы разные sentinel; отказ auth между двумя обращениями задачи (`GetMentorGroups` → question → `GetUserByID`) выглядел бы штатным предупреждением; терминальный исход расширялся бы на HTTP-путь, которого бриф не называет.

### D5: Терминальный исход — в cases, по sentinel, только для отчёта сессии

- `DeliverySessionResult`: после `GetLinkedUsers` ошибка с `errors.Is(err, entities.ErrNotFound)` → запись Warn с атрибутом `user_id`, задача возвращает `nil` и не попадает в канал ошибок. Отчёт не формируется.
- `ErrNotFound` в этой точке означает пустого получателя (ответ D1); любое сообщение `Error` от auth уже превратилось в `ErrInternal` на шаге 2.
- Ошибки остальных обращений к auth в задачах (`GetGroupTitleByID`, `GetMentorGroups`, `GetUserByID`) остаются ошибками: уходят в канал ошибок → запись Error. Существующие ветки, код cases в них не меняется.
- Ветку «ошибка `GetLinkedUsers` не `ErrNotFound`» в `DeliverySessionResult` охраняет отдельный тест (задача 3.3): без него реализация, возвращающая `nil` для любой ошибки, пройдёт все тесты change, а отказ auth снова станет неотличим от штатного исхода.
- Текст сообщения Warn — не контракт; контракт — уровень Warn, атрибут с идентификатором и отсутствие записи Error.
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

Код выхода — контракт compose: `service_completed_successfully` у `question_app`, `notificationhub_app`, `reporting_app`.

Альтернатива: вынести тело `main` в функцию с юнит-тестом — отвергнута: тест потребовал бы мок `nats.JetStreamContext` ради трёх строк и всё равно не проверил бы код выхода.

### D10: Swagger auth — разблокировка генерации

- В `taskfile.yml` задача `swag_gen_auth` получает `--exclude internal/adapter`: в адаптерах auth аннотаций нет, с флагом генерация воспроизводит закоммиченный файл (swag v1.16.4).
- Из аннотации `GetMentorGroups` убирается `@Failure 404` — код недостижим после D3. `task swag_gen_auth` перегенерирует `api/http/v1/auth/swagger.json`: дифф — только ответ 404 у `mentor-groups`.
- Правка `taskfile.yml` идёт отдельным коммитом, не смешивается с бизнес-изменениями.

## Трассировка

Сокращения: `RD` — `specs/report-delivery/spec.md`, `AHA` — `specs/auth-http-access/spec.md`, `PR` — `proposal.md`, раздел What Changes.

| Требование / сценарий | Элементы дизайна |
|---|---|
| RD «Результат сессии без получателя», сценарий «Студент без ментора завершил сессию» | D1 (хранилище, gRPC), D4 (`GetLinkedUsers`), D5 (`DeliverySessionResult`) |
| RD, сценарий «Ментор удалён до обработки события» | D1 (NULL в колонках ментора), D4, D5 — тот же путь, что и предыдущий сценарий |
| RD «Изоляция воркеров от паники», сценарий «Задача паникует» | D6 |
| RD «Ответ auth без данных не приводит к падению», сценарии «Пользователь не найден», «Группа не найдена» | D4 (шаг 2: `ErrInternal` без паники), D7 (проверяемость адаптера) |
| AHA MODIFIED «Авторизация по правам на маршрутах», сценарий «Ментор запрашивает свои группы» | D2 (несовпадения нет — обработчик выполняется) |
| AHA «Владелец запроса групп ментора» | D2 |
| AHA «Пустой список групп не является ошибкой» | D3 (HTTP и gRPC), D10 (документация контракта) |
| PR: CI `.env` | D8 |
| PR: мигратор | D9 |
| PR: обновление затронутой документации | D10, раздел «Документация» |

Пункты tooling (`PR`: CI `.env`, мигратор) спекой не покрываются и дельта-спека не нужна: это свойство сборки, прецедент — `harden-tests` (`skip_specs`). Трассировка — бриф `study_platform-kkk.1` (пункт 4) и `proposal.md`.

## Границы слоёв

Направление зависимостей не меняется: `entities` ← `cases` ← `ports` / `adapters`; wiring — в `pkg/application`.

| Пакет | Слой | Изменение | Импорты |
|---|---|---|---|
| `auth/internal/entities/linked_users.go` | entities | комментарий-инвариант (D1) | без изменений |
| `auth/internal/adapter/storage/postgres/storage.go` | adapter | NULL-скан (D1), пустой срез (D3) | `entities`, `cases/common`, `toolkit/pkg/tracer` — как сегодня |
| `auth/internal/port/grpc/private/server.go` | port | `Recipient: nil` (D1) | без новых |
| `auth/internal/port/http/public/server.go` | port | проверка владельца (D2), аннотация (D10) | `toolkit/pkg/accessor` — уже импортирован |
| `reporting/internal/adapter/auth_service/auth.go` | adapter | nil-guard (D4), опции (D7) | добавляется `google.golang.org/grpc` |
| `reporting/internal/cases/reporting_service.go` | cases | терминальный исход (D5), `runTask` (D6) | `entities`, стандартная библиотека |
| `reporting/pkg/application/application.go` | wiring | без изменений | — |
| `toolkit` | — | без изменений | — |

- `cases` обоих сервисов не узнаёт транспорт: auth-commands не меняются, reporting действует по sentinel из своего `entities`.
- Обобщений для двух и более сервисов нет: nil-guard специфичен для единственного потребителя gRPC auth. Новый интерфейс не вводится.

## Доменная модель

- **auth, `LinkedUsers`** — связка «студент → получатель отчёта». Инвариант: студент есть всегда; получатель может отсутствовать (нет группы или ментор удалён). Нарушение первой части недостижимо — хранилище создаёт студента после успешного скана строки, — поэтому код сущности не меняется, а вторая часть фиксируется комментарием на поле `Recipient`: читатель типа видит, что `nil` — легитимное значение, а не ошибка (альтернатива (г) D1).
- **auth, `Group`, `User`** — без изменений.
- **reporting, `LinkedMentorAndStudent`** — без изменений: после D4 адаптер возвращает объект только с обоими участниками, отсутствие получателя выражается ошибкой `ErrNotFound`, а не полузаполненной структурой.
- **reporting, решение «подтверждать и не формировать отчёт»** — правило сценария использования, живёт в cases (D5), не в адаптере и не в порту.

## Модель ошибок

Новые sentinel не вводятся.

| Слой | Ошибка | Источник | Транспорт |
|---|---|---|---|
| auth | `ErrNotFound` | `GetLinkedUsers`: нет студента | `Error.message` в gRPC-ответе (контракт не меняется) |
| auth | `ErrInternal` | `GetLinkedUsers`: сбой скана или разбора | `Error.message` в gRPC-ответе |
| auth | `ErrForbidden` | HTTP-обработчик: субъект ≠ `user_id` | 403 через `errProcessing` (существующий маппинг) |
| reporting | `ErrInternal` | адаптер: ошибка транспорта или непустой `Error` — во всех четырёх методах | канал ошибок → Error |
| reporting | `ErrNotFound` | адаптер: пустой `Recipient` в `GetLinkedUsers` (для ответов, которых auth не даёт, — защита контракта) | D5: Warn и подтверждение — только в точке `GetLinkedUsers` |
| reporting | `ErrInternal` | `runTask`: паника | канал ошибок → Error |

- Все обёртки — `github.com/pkg/errors` с сохранением цепочки: `errors.Is` до sentinel доходит, текст `Error.message` от auth сохраняется в обёртке и не проглатывается.
- Терминальный исход — не ошибка: задача возвращает `nil`, спан не помечается ошибкой.

## Швы для тестов

Существующие сигнатуры не меняются, если не указано иное. Скелет с `panic("not implemented")` нужен только для новых сигнатур D7. `runTask` (D6) неэкспортируемый — скелет не нужен, тест идёт через публичный API.

**auth**

| Сценарий | Уровень | Шов | Наблюдаемое |
|---|---|---|---|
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
| RD «Ответ auth без данных», RD «Студент без ментора» — ответ без получателя | изолированный, `reporting/internal/adapter/auth_service` | `authservice.NewAuthService(port, authservice.WithDialOptions(…))` (скелет); `grpc/test/bufconn`; fake `authv1.AuthServiceServer` с ответом из таблицы D4 | успех: результат; `Error` непуст: `errors.Is` до `ErrInternal`, текст — в обёртке; пустой `Recipient`: `errors.Is` до `ErrNotFound`, записей Error нет. Только достижимые ответы |
| RD «Студент без ментора», RD «Ментор удалён» — исход | unit, `reporting/internal/cases` | `cases.NewReportingService(…)` с `workersLimit = 1`; моки `cases/testdata`; `MockAuthClient.GetLinkedUsers` → `ErrNotFound`; `DeliverySessionResult` | `nil`; `ReportEvent` не вызван; запись Warn с `user_id`; записей Error нет |
| Охрана условия D5: отказ auth в пути сессии | unit, тот же пакет | `MockAuthClient.GetLinkedUsers` → `ErrInternal`; следом корректная задача | задача возвращает ошибку: запись Error есть; `ReportEvent` не вызван; следующая задача дошла до `ReportEvent` |
| RD «Задача паникует» | unit, тот же пакет | `MockAuthClient.GetLinkedUsers` → `panic`; следующая задача — корректная | тест-процесс жив; Error содержит значение паники; следующая задача дошла до `ReportEvent` |

- Шов D7: `client.New` подставляет значения по умолчанию (insecure credentials, tracer-интерцептор) только при пустом списке опций. Тест с bufconn обязан передать `grpc.WithTransportCredentials(insecure.NewCredentials())` вместе с `grpc.WithContextDialer(…)`, иначе упадёт по причине, не связанной с D4. Адрес — со схемой `passthrough`: `passthrough:///bufnet`; без неё gRPC отдаёт `bufnet` DNS-резолверу, и все кейсы падают с `name resolver error: produced zero addresses`.
- Тест «Охрана условия D5» зелёный до правки — тот же статус, что у 2.3. Он не фиксирует новое поведение, а охраняет else-ветку условия из D5: терминальный исход не должен поглотить отказ auth. Снимать его как «зелёный до реализации» нельзя.
- Тесты адаптера пишутся только на достижимые ответы (таблица D4). Защита контракта на шаге 3 тестом не покрывается: сценарий, которого auth не даёт, не может случиться.
- `GetMentorGroups` не меняется — теста нет, неизменность подтверждает ревьюер.
- Сценарии RD «Пользователь не найден» и «Группа не найдена» в cases отдельного теста не имеют: после адаптера ошибка уходит в существующую ветку ошибок, которую дифф не затрагивает; неизменность подтверждает ревьюер.
- Лог наблюдается через `slog.SetDefault` с подменённым обработчиком; тесты с подменой не параллелятся.
- Момент завершения задачи без отчёта наблюдается по следующей (маркерной) задаче при одном воркере: канал FIFO.
- Красная фаза сценария паники — падение тест-процесса: до D6 паника в горутине роняет пакет.

**Почему без L2-теста для RD.** Наблюдаемое на стенде (подтверждение, отсутствие redelivery, пустой `report.*`, отвечающий HTTP) выполняется на коде до правки: подтверждение идёт до задачи. Такой тест зелёный до реализации и не замечает ни возврата скана NULL, ни nil-разыменования в gRPC-обработчике auth — обе регрессии снова дают запись Error и подтверждение. RD доказан уровнями 1.2 (хранилище), 1.3 (gRPC auth), 3.2 (адаптер reporting), 3.3 (cases). Единственное различие до и после на стенде — уровень записи в логе reporting — доказано unit-тестами 3.2 (адаптер не пишет Error) и 3.3 (cases пишет Warn).

**tooling** — юнит-тестов нет, проверка командами в задачах группы 4. Для мигратора тест потребовал бы мок `nats.JetStreamContext` ради трёх строк и всё равно не проверил бы код выхода; шаг CI проверяет сам CI.

## Паттерны

Новых паттернов нет — одобрение владельца не требуется.

| Паттерн | Применение |
|---|---|
| command, factory | auth: `GetLinkedUsersCommand`, `GetMentorGroupsCommand`, `CommandFactory` — без изменений |
| options | reporting: `authservice.Option`, `WithDialOptions` — шов теста D7; тот же приём, что `StorageOption`, `ServerOption`, `CommandFactoryOption` |

ADR не заводится: решений уровня системы нет. Опциональный получатель фиксируется спекой `auth-grpc-contract` (`unify-contracts`), проверка владельца по субъекту снимается вместе с параметром пути там же, recover пересматривается в `reporting-notification-resilience`.

## Документация

| Файл | Действие | Задача |
|---|---|---|
| `api/http/v1/auth/swagger.json` | перегенерация после правки аннотации (D10) | 2.6 |
| `docs/auth/docs.md` | дополнить разделы HTTP API и gRPC API только изменяемыми операциями: `mentor-groups` (владелец, пустой массив вместо 404), `GetLinkedUsers` (получатель может отсутствовать); остальное — `rewrite-docs` | 1.4, 2.7 |
| `taskfile.yml` | `swag_gen_auth` с `--exclude` (D10) | 2.5 |

Не затронуты (сверено): `readme.md` — последовательность и права не меняются; `reporting/docs/case.md` — обработку `sessions.result` не описывает; `AGENTS.md`, `CLAUDE.md` — правила не меняются.

## Risks / Trade-offs

- **`Recipient: nil` на wire** → единственный потребитель учтён в D4; при появлении новых правило закрепляет `auth-grpc-contract`.
- **Ментор не найден в HTTP-пути отчёта** (`GetUserByID`; гонка «ментор удалён между интроспекцией и задачей») и **группа студента не найдена в пути сессии** (`GetGroupTitleByID`; битая ссылка на группу) → запись Error, а не Warn, отчёт не формируется: по контракту эти случаи неотличимы от отказа auth; классификация — статус-коды в `unify-contracts`. Для группы это лучше нынешнего — пустого названия как успеха: ошибка возникает на границе адаптера с текстом auth, а не позже в `NewSessionResult` как `ErrInvalidParam`.
- **Ментор без групп в `GET /passed-topics`** → отчёт по-прежнему не формируется (`NewPassedTopicsReport` отклоняет пустой список студентов); меняется только текст ошибки в логе. Поведение для клиента не меняется.
- **Подтверждение до выполнения задачи** → отчёт теряется при падении процесса или ошибке задачи. Существующее поведение; повторы и backoff — `reporting-notification-resilience`.
- **Развертывание auth и reporting в любом порядке** → безопасно: новая reporting со старым auth получает `ErrInternal` как сегодня; старая reporting с новым auth — `ErrInternal` («nil users info»), без паники.
- **`recover` глотает и паники скелетов** → после D6 `panic("not implemented")` в задаче не роняет тест-пакет. Остаточные скелеты ловит гейт оркестратора (`grep`).
- **Аннотации в адаптерах auth выпадут из swagger** → их там нет; дрейф генерируемых контрактов ловит CI в `unify-contracts` (D6 того change).

## Migration Plan

Миграций данных и смены контрактов нет. Откат — revert. Для фронта меняются только ответы `mentor-groups`: ментору без групп 404 → 200 `[]`; запрос чужих групп → 403.

## Open Questions

Нет.
