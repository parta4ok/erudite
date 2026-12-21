# Design: refactor-foundation

## Context

Мотивация — в `proposal.md` (Why). Здесь только состояние, которое определяет решения; все утверждения сверены с кодом на `672c6ca`, а проектные посылки — экспериментами на копии репозитория вне рабочего дерева (результаты отмечены «проверено»).

**Импорты по слоям** (матрица `go list ./...`, production-код):

| Слой | Импортирует внутри модуля | Нарушения |
|---|---|---|
| `*/internal/entities` | ничего (внешние — только stdlib и `github.com/pkg/errors`) | нет |
| `*/internal/cases` | свой `entities`, `toolkit/pkg/tracer` | нет |
| `*/internal/port` | свой `entities`, свой `pkg/dto`, toolkit | нет |
| `*/internal/adapter` | свой `cases`, `entities`, свой `pkg/dto`, toolkit | `auth/.../introspector` → `auth/internal/port`; `question/.../storage/postgres` → `port/http/public` (пустой импорт). Импорт `pkg/dto` адаптером правилами не запрещён и здесь не трогается |

Тестовые файлы `entities` и `cases` импортируют `gomock`, `testify`, `uuid` и свои `testdata`; каталоги `testdata` не загружаются шаблоном `./...` и линтером не видны. `uuid` в production-коде `entities` нет — только в `auth/internal/entities/user_test.go`.

**HTTP-порт toolkit** (`toolkit/pkg/port/http/http_port.go`): роутер chi собирается внутри `Start` (строки 77–111); middleware подключаются через `Use` и действуют на все маршруты; у middleware интроспекции есть только явный список пропускаемых путей (`WithSkipPaths`). `http.Server.WriteTimeout` равен `Config.Timeout` (строка 95).

**Запуск и соединения.** `BaseApplication.RunAndAwait` стартует все порты параллельно и завершает процесс при ошибке любого порта. NATS-публикатор toolkit (`broker/nats/publisher`) соединяется в конструкторе, но хранит только `JetStreamContext`; порт потребителя (`port/nats`) хранит `*nats.Conn` и соединяется в `Start`. Хранилища создают пул через `pgxpool.New`, который не устанавливает соединение до первого запроса. auth подключает NATS-публикатор на старте (`auth/pkg/application/application.go:71–81, 227–237`), но `auth_app` в compose зависит только от `postgres`.

**gRPC.** grpc-go v1.75.0 не регистрирует службу здоровья автоматически (`server.go`, `NewServer`); `health.Server.Check` возвращает `NotFound`, пока не вызван `SetServingStatus`.

**Зависимости сервисов по wiring** (уточнено по коду; в черновике от 08.12 были указаны не все):

| Сервис | Зависимости |
|---|---|
| auth | PostgreSQL, NATS (публикатор события динамической регистрации) |
| question | PostgreSQL, NATS (публикатор), gRPC auth (интроспекция) |
| reporting | NATS (потребитель и публикатор), gRPC auth, HTTP question (приватный порт) |
| notificationhub | NATS (потребитель); HTTP-порта нет |

**Стенд.** У контейнеров приложений нет `healthcheck`; образы собраны на `alpine:latest` (BusyBox `wget` доступен: проверено — 200 даёт код 0, ошибка HTTP и отказ соединения — код 1). L2-тесты последовательные (`t.Parallel()` в `test/l2` нет), адреса хостов захардкожены (`localhost:8090`, `:8080`, `:8070`), выполняются на хосте, где доступен `docker compose`.

**Моки.** 27 директив `//go:generate mockgen` в режиме `-source` вызывают бинарник из `PATH`; пути библиотеки в директивах нет.

## Goals / Non-Goals

**Goals:**

- Правила импортов падают в CI, а не всплывают в ревью; исправленные нарушения защищены от повторения.
- Процесс и его зависимости различимы снаружи; стенд стартует в порядке «инфраструктура → миграции → приложения» и сообщает о неготовности.
- Моки генерируются сопровождаемой библиотекой; регенерация воспроизводима.
- Мёртвый код и опечатки убраны до масштабных changes, чтобы их диффы не смешивались с механическими правками.
- Документация правил не содержит утверждений, которых нет в коде.

**Non-Goals** (закреплены за другими change программы):

- изменение бизнес-поведения, контрактов HTTP/gRPC/событий, схемы конфигурации, кроме ключей порта проверок состояния notificationhub (`unify-config-observability`);
- coverage-гейт, изоляция и структура L2 (`harden-tests`);
- полная актуализация `question/docs`, `docs/**` (`rewrite-docs`);
- обратная сторона мигратора NATS (`study_platform-87l`), секреты в CI action (`study_platform-7dp`);
- закрепление базового образа по версии и непривилегированный пользователь в `dockerfile` — найдено при исследовании, в бриф не входит (см. «Решения, ожидающие владельца», З4).

## Решения, ожидающие владельца

Артефакты написаны под рекомендуемый ответ. Иное решение меняет только названные пункты.

| № | Вопрос | Рекомендация (принято в дизайне) | Что меняется при ином ответе |
|---|---|---|---|
| О1 | Новая зависимость `go.uber.org/mock` вместо `github.com/golang/mock`. Разрешена в принципе 08.12.2026. | Принять: D3. В `go.mod` одна строка заменяется другой (`github.com/golang/mock v1.6.0` → `go.uber.org/mock v0.6.0`), косвенных зависимостей не добавляется; регенерация 27 моков проверена на копии и воспроизводима (D3, задачи 1.2, 1.3). | — |
| О2 | Новый внешний артефакт: образ `migrate/migrate:v4.17.1` в compose. | Принять: D10. Та же версия, что CI устанавливает на хост сегодня. | Собственный образ мигратора в репозитории по образцу NATS: либо Go-зависимость `golang-migrate` в `go.mod` (новая зависимость), либо загрузка того же бинарника при сборке образа. |
| З1 | У notificationhub нет HTTP-порта: проверкам состояния нужен отдельный слушатель и новый ключ конфигурации. | Добавить порт только для проверок состояния: D9. | Отказ от HTTP-проверок в notificationhub: из спеки уходят упоминания notificationhub, `healthcheck` его контейнера становится процессным, D9 и задачи 5.3, 6.2 (строка notificationhub) удаляются. |
| З2 | Какую проверку использует `healthcheck` контейнера: черновик от 08.12 указывал `/health/live`. | `/health/ready`: «здоров» означает «готов»; `up --wait` становится барьером готовности для L2. | `/health/live`: правится одна строка `test` в каждом `healthcheck`, сценарий «Контейнер приложения unhealthy» исключается из спеки. |
| З3 | Кодировать ли в depguard изоляцию `port` и `adapter` друг от друга. `AGENTS.md` этого прямо не требует, задача `study_platform-bkr` говорила «без ограничений». | Кодировать в обе стороны: иначе перенос `CommandFactory` ничем не защищён. | Только правила `entities` и `cases`: из D1 уходят списки `port` и `adapter`, из задачи 2.6 — соответствующая строка `AGENTS.md`. |
| З4 | Не входит в бриф: образы приложений собираются на `alpine:latest` и работают от root. | Отдельная bd-задача и PR; в этот change не включать. | Включение в change добавляет две задачи в группу 5. |

**Одобрение владельца (заполняется после гейта):** ______

## Decisions

### D1: depguard — правила по слоям

Правила разделены по каталогам слоёв, а не по сервисам: видимость `internal/` в Go уже запрещает сервису импортировать внутренние пакеты другого сервиса, поэтому общие префиксы точны.

| Список | Файлы | Правило |
|---|---|---|
| `entities` | `**/internal/entities/**` | разрешены `$gostd`, `github.com/pkg/errors`, свои `…/internal/entities` всех сервисов |
| `cases` | `**/internal/cases/**` | как `entities`, плюс свои `…/internal/cases` и `github.com/parta4ok/kvs/toolkit/pkg/tracer` |
| `port` | `**/internal/port/**` | запрещены свои `…/internal/adapter` |
| `adapter` | `**/internal/adapter/**` | запрещены свои `…/internal/port` |

- `depguard` добавляется в `linters.enable`; `depguard` добавляется в существующее правило исключения для `_test\.go`. Каталоги `testdata` линтер не загружает.
- Проверено (golangci-lint 2.14.0, версия dockerfile и CI): на текущем коде ровно два срабатывания — оба известные нарушения; запрещённые импорты, добавленные в `entities`, `cases` и `port`, ловятся каждый своим списком; импорт в `_test.go` не сообщается.

Что сознательно не кодируется: allow-list для `port`/`adapter` (перечислял бы сторонние библиотеки и связал бы линтер с согласованием зависимостей), запрет `internal/*` → `pkg/application` (компилятор уже запрещает цикл для подключённых пакетов), правила для `toolkit`, `cmd`, `pkg/dto` (в `AGENTS.md` их нет).

Альтернативы. (а) Только буквальные правила `AGENTS.md` (`entities`, `cases`) — отвергнута: исправление `adapter → port` в D2 осталось бы незащищённым. (б) Проверять и тесты — отвергнута: для `entities` пришлось бы разрешить `gomock`, `testify`, `uuid` и `testdata`; циклы импортов внутренних тестов уже запрещены компилятором.

### D2: интерфейс `CommandFactory` — в `cases`

- `auth/internal/port/command_factory.go` переносится в `auth/internal/cases/command_factory.go` без изменения сигнатур. Каталог `auth/internal/port/` остаётся только с подкаталогами `grpc`, `http`; `auth/internal/port/testdata/` удаляется.
- Коллизия имён: в `cases` уже есть структура `CommandFactory`. Интерфейс получает имя `cases.CommandFactory`, структура становится неэкспортируемой `commandFactory`, `NewCommandFactory` возвращает интерфейс. Единственный потребитель конкретного типа — сам пакет.
- Мок регенерируется в `auth/internal/cases/testdata/command_factory.go` (директива переезжает вместе с интерфейсом).
- Потребители меняют только тип параметра и импорт: `port/http/public/server.go`, `port/grpc/private/server.go`, `adapter/introspector/command_introspector.go`, `pkg/application/application.go`. После правки адаптер интроспектора импортирует `cases`, а не `port`.
- Поведение не меняется: `cases/command_factory_test.go` не правится; тесты трёх пакетов-потребителей меняют только импорт мока.

Альтернативы. (а) Интерфейс в `cases/common` — отвергнуто: там лежат исходящие интерфейсы, которые реализуют адаптеры для cases; смешение входящего и исходящего портов в одном пакете. (б) Оставить интерфейс в `port`, а адаптеру интроспектора объявить свой узкий интерфейс `NewIntrospectCommand` — отвергнуто: бриф прямо требует перенос в `cases`, для одной роли появилось бы два типа. (в) Переименовать интерфейс, сохранив структуру `CommandFactory` экспортируемой, — отвергнуто: имя роли естественнее у интерфейса, у структуры внешних потребителей нет.

### D3: `go.uber.org/mock` v0.6.0

- `go.mod`: `github.com/golang/mock v1.6.0` → `go.uber.org/mock v0.6.0` (последняя версия на `proxy.golang.org`, 2025-08-18). Проверено: `go get … github.com/golang/mock@none && go mod tidy` меняет в `go.mod` ровно эти две строки, косвенные зависимости не появляются; в `go.sum` добавляются две строки нового модуля и уходят строки старого и его графа.
- Директивы `//go:generate mockgen …` не меняются: они вызывают бинарник из `PATH` и не содержат пути библиотеки. Версия генератора закрепляется в документации: `go install go.uber.org/mock/mockgen@v0.6.0`.
- Регенерация: 27 моков. Проверено на копии: все 27 файлов меняются (заголовок `Generated by this command`, поле `isgomock struct{}`, `interface{}` → `any`); повторная генерация байт-в-байт совпадает; `go build`, `go vet` с тегами `KVS_TEST_L1`, `KVS_TEST_L2`, `KVS_TEST_CONCURRENT`, unit-тесты и `KVS_TEST_CONCURRENT` с `-race` зелёные при замене только пути импорта в тестах.
- `notificationhub/internal/cases/testdata/auth_client.go` удаляется: мок интерфейса `AuthClient`, которого в notificationhub больше нет; директивы для него нет, регенерация его не обновляет.
- Проверка регенерации — разовая, в задаче 1.3: после `go generate ./...` рабочее дерево чисто по `*/testdata/`.

Альтернативы. (а) Директива `tool` в `go.mod` или `go run go.uber.org/mock/mockgen@v0.6.0` в каждой директиве — отвергнуты: добавляют зависимости генератора (`golang.org/x/mod`, `golang.org/x/tools`, `github.com/yuin/goldmark`) в `go.mod`/`go.sum` или правку 27 директив ради закрепления версии, которую закрепляет одна строка документации. (б) Постоянный drift-check моков в CI — отвергнут: устаревший мок ломает компиляцию тестов, что уже ловится `go test ./...`.

### D4: мёртвый код и sentinel

Каждый пункт сверен поиском использований по репозиторию.

| Что | Где | Основание |
|---|---|---|
| пакет `generator/unix_time` | `question/internal/adapter/generator/unix_time/generator.go` | ни одного импорта (`go list`) |
| `dto.UserClaimsDTO` | `auth/pkg/dto/claims_dto.go` | ни одного использования; `jwt_provider` имеет свой тип с тем же именем — не трогается |
| `DefaultTopicLimit` | `auth/internal/adapter/storage/postgres/storage.go:23–25` | в auth не используется; одноимённая константа question используется (`:63`) — не трогается |
| `DefaultTopicTimeLimit` | `question/internal/entities/init_session_state.go:10–12` | ни одного использования |
| `HTTPFormat` | `notificationhub/internal/entities/message.go:9–11` | ни одного использования |
| `SessionFinishedEventType` | `question/internal/adapter/message_broker/nats/publisher.go:19–21` | ни одного использования |
| `TitlePrefix` | `notificationhub/internal/adapter/notifier/mail/base/notifier.go:19–21` | ни одного использования |
| ветка `InitState` в `StoreSession`, `makeInitStateSessionQuery` | `question/internal/adapter/storage/postgres/storage.go:192–193, 576–580` | `CreateSession` вызывает `StoreSession` только после `SetQuestions`, который переводит состояние Init → Active (`init_session_state.go:41–42`); ветка достижима только из L1-теста |
| `GetEventTimeout` | `question/.../config/config.go:106–108`, `notificationhub/.../config/config.go:73–75` | ни одного вызова |
| `GetNatsSubject` в auth | `auth/.../config/config.go:139–141` | вызывают только question, reporting, notificationhub |
| `GetAuthConn` в notificationhub | `notificationhub/.../config/config.go:69–71` | вызывают только question и reporting |
| ключи без читателей | `nats.event_timeout` — все четыре `deployment/*.yaml`; `nats.subject` — `deployment/auth.yaml:29`; `auth_service.address` — `deployment/notificationhub.yaml:15–16` | читатели отсутствуют (см. три строки выше) |
| проверки `pgx.ErrNoRows` после `Query` | auth `storage.go:577, 623, 721`; question `storage.go:698, 828, 864` | `Query` не возвращает `ErrNoRows` — только `QueryRow(...).Scan` |
| `ErrReportingServiceStopped` | `reporting/internal/cases/reporting_service.go:16–19` | sentinel вне `entities`; используется только внутри cases (`:150, 210, 285`), тестами не упоминается |

- После удаления ветки `InitState` состояния, отличные от `ActiveState` и `CompletedState`, получают в `StoreSession` явный ответ `ErrInvalidState` вместо недостижимой записи. Ветка чтения `InitState` в `recoverSession` (`storage.go:383–398`) остаётся: терпит строки, оставшиеся от старых версий, и будет пересмотрена вместе с восстановлением сессий в `question-session-domain`.
- `ErrReportingServiceStopped` переносится в `reporting/internal/entities/errors.go` с тем же текстом; `errors.Is` не меняется.
- Перекрёстные ссылки: `question-session-domain` (outbox) снова использует ключ `nats.event_timeout` для question и добавит его заново; `reporting-notification-resilience` (задача 3.3) упоминает `TitlePrefix` — при планировании того change ссылку убрать.

### D5: переименования — только идентификаторы, пакеты и сообщения

Публичные контракты (JSON, proto, subject NATS, пути) не меняются. Таблица черновика от 08.12 сверена с кодом: пункт `creaure` в коде отсутствует и удалён; пункты, помеченные «+», найдены сверкой по словарю при проектировании и в таблице отсутствовали.

**Идентификаторы (production-код)**

| Было | Стало | Где |
|---|---|---|
| `CovertToFormat` | `ConvertToFormat` | `reporting/internal/entities/representer.go:5`, `adapter/representer/representer.go:25`, `cases/reporting_service.go:300`; мок |
| `Proccess` | `Process` | `reporting/internal/adapter/representer/strategy.go:7`, `representer.go:40`, обе стратегии |
| `GetQueueimit` | `GetQueueLimit` | `reporting/internal/adapter/config/config.go:111`, `pkg/application/application.go:190` |
| `groupTitile` | `groupTitle` + | `reporting/internal/cases/reporting_service.go:246, 259` |
| `splitted` | `parts` + | `reporting/internal/entities/session_result.go:99–100` |
| `forbidded` | `forbidden` | `question/internal/cases/session_service_base.go:95, 102` |
| `qusetion` | `question` | `question/internal/entities/completed_session_state.go:104–105` |
| `qestions` | `questions` + | `question/internal/entities/session_state.go:20`, `session.go:108–109`, `init_session_state.go:35–41`; мок |
| `sesseionResult` | `sessionResult` | `question/internal/adapter/storage/postgres/storage.go:274, 283` |
| `requestdTopics` | `requestedTopics` + | `question/internal/adapter/storage/postgres/storage.go:793, 803` |
| `studentds` | `students` + | `question/internal/cases/storage.go:16`, `adapter/storage/postgres/storage.go:817, 857`; мок |
| `ErrUnprocessibleEntity` | `ErrUnprocessableEntity` + | `question/internal/entities/errors.go:9`, `user_answer.go:12` |
| `croneJobType` | `cronJobType` + | `toolkit/pkg/cron/cron.go:22, 82` |

**Сообщения (строки логов и ошибок)**

| Было | Стало | Где |
|---|---|---|
| `user anwer has invalid` | `user answer has invalid` | `question/internal/entities/completed_session_state.go:74` |
| `provider %s is not is not avaliable` | `provider %s is not available` | `auth/internal/cases/command/dynamic_registration_command.go:84` |
| `generateted …` | `generated …` + | `auth/internal/cases/command/dynamic_registration_command.go:91, 119` |
| `IsHash failire`, `approvePassword failire` | `… failure` | `auth/internal/cases/command/signin_command.go:61–69` |
| `greater then lentgh 4` | `greater then length 4` | `question/internal/entities/question.go:57, 68` |
| `getQuestionsByID strarted` | `getQuestionsByID started` | `question/internal/adapter/storage/postgres/storage.go:489` |
| `shudown …` | `shutdown …` | `toolkit/pkg/cron/cron.go:71, 76` |
| `Failed to nak buiseness message` | `Failed to nak business message` | `reporting/internal/port/nats/consumer.go:74`, `notificationhub/internal/port/nats/consumer.go:80` |
| `GetGetUserByID started` | `GetUserByID started` | `reporting/internal/adapter/auth_service/auth.go:164` |
| `sended`, `unsended` | `sent`, `unsent` + | `question/internal/adapter/storage/postgres/storage.go:965–966, 981–982, 1048–1049` |
| `existings topics` | `existing topics` + | `question/internal/adapter/storage/postgres/storage.go:806` |

**Пакеты**

| Было | Стало | Импортёры |
|---|---|---|
| `auth/internal/adapter/hasher/bcryption` | `…/hasher/bcrypt` | `auth/pkg/application/application.go:11, 108` |
| `auth/internal/adapter/generator/google` | `…/generator/uuid` | `auth/pkg/application/application.go:10, 120` |

**Тестовый код (правит тестировщик)**: `CovertToFormat` в `reporting_service_test.go:55`, `reporting_service_delivery_test.go:103`, `reporting_service_concurrent_test.go:454, 499, 551, 598`; утверждение `lentgh` в `question/internal/entities/question_test.go:194`; `messgeBroker` (`auth/internal/cases/command_factory_test.go:22, 67, 92`), `quesionMap` (`question/internal/entities/session_test.go:43, 45`), `updateSerrings` (`auth/internal/cases/command/update_user_command_test.go:27, 52, 63, 70, 101`) +.

Не переименуются: `marshalling`, `cancelled`, `behaviour` (британское написание, а не опечатка); стилистические огрехи (`percents`, `signed of jwt failure`) — вне категории опечаток.

### D6: проверки состояния — в toolkit, вне middleware

- `toolkit/pkg/httpx`: `WriteHealthOK(w)` — 200 и `{"status":"ok"}`; `WriteHealthDegraded(w, deps []string)` — 503 и `{"status":"degraded","dependencies":[…]}`; обе ставят `Content-Type: application/json`.
- `toolkit/pkg/port/http`: сборка обработчика выносится из `Start` в неэкспортируемый `(*Port).handler() http.Handler`. Обработчик верхнего уровня по пути запроса: `/health/live` (`GET`) → `WriteHealthOK`; `/health/ready` (`GET`) → проверки D7; остальное — chi-роутер с middleware и бизнес-маршрутами, как сегодня.
- Проверки состояния регистрирует порт toolkit всегда, на каждом HTTP-порту сервиса; опции включения нет.
- Проверки состояния не проходят через middleware интроспекции и трассировки: отвечают без токена и не создают спаны на каждый запрос проб.

Альтернативы. (а) Добавить пути проверок в `WithSkipPaths` middleware в wiring каждого сервиса — отвергнуто: три сервиса дублируют список, новый сервис остаётся без проверок; трассировка всё равно создаёт спаны. (б) Отдельный слушатель проверок состояния в каждом сервисе — отвергнуто: четыре новых ключа конфигурации ради того, что даёт один обработчик; для notificationhub это всё же необходимо (D9), поскольку у него нет HTTP-порта. (в) Экспортируемый `Port.Handler()` для тестов — отвергнуто: публичный API без потребителя вне тестов; тест toolkit идёт изнутри пакета (прецедент — `toolkit/pkg/middleware/introspection_test.go`).

### D7: readiness — проверки зависимостей

- Сигнатура единая для всех проверок: `type ReadinessCheck func(ctx context.Context) error`; непустая ошибка означает «зависимость недоступна». Опция `httpport.WithReadinessCheck(name string, check ReadinessCheck) Option`: пустое имя или `nil`-проверка — ошибка `ErrInvalidParam` в `NewPort`.
- Обработчик `/health/ready` выполняет проверки последовательно, в порядке регистрации, под одним контекстом с бюджетом `Config.Timeout / 2`. Все проверки выполняются: в ответ перечисляются все недоступные зависимости. Бюджет меньше `WriteTimeout` сервера (`Config.Timeout`), чтобы ответ 503 успел записаться и при зависшей проверке.
- Обработчик не логирует: проба приходит каждые 10 секунд, повторяла бы в лог то, что уже видно в ответе и в статусе контейнера.

| Сервис | Имя | Проверка |
|---|---|---|
| auth | `postgres` | `(*postgres.Storage).Ready(ctx)` — `Pool.Ping` |
| auth, question | `nats` | `(*publisher.Publisher).Ready(ctx)` — соединение установлено |
| question | `postgres` | `(*postgres.Storage).Ready(ctx)` |
| question | `auth` | `(*authclient.AuthClient).Ready(ctx)` — D8 |
| reporting | `nats` | `(*natsport.Port).Ready(ctx)` — соединение потребителя установлено |
| reporting | `auth` | `(*authclient.AuthClient).Ready(ctx)` |
| reporting | `question` | `(*questionclient.Client).Ready(ctx)` — `GET {basePath}/health/live`, успех при 200 |
| notificationhub | `nats` | `(*natsport.Port).Ready(ctx)` |

- Проверки добавляются на конкретных типах: `Ready(ctx) error` у `(*postgres.Storage)` в auth и question, у `publisher.Publisher` (хранит `*nats.Conn` дополнительно к `JetStreamContext`), у `port/nats.Port`. Интерфейсы cases (`Storage`, `SessionStorage`) не расширяются: у cases нет потребности в `Ping`.
- Wiring держит конкретные адаптеры и передаёт методы как значения: один и тот же набор проверок регистрируется на каждом HTTP-порте сервиса. Пересылающие `Ready` появляются в адаптерах `question/.../introspector/auth_service`, `reporting/.../auth_service`, `reporting/.../question_service` — wiring работает с их типами.
- Сервисная зависимость проверяется по живости, а не по готовности: отказ базы question не делает reporting неготовым (сценарий «Отказ зависимости не распространяется каскадом»).
- В reporting есть два NATS-соединения — порта потребителя и публикатора; проверяется соединение потребителя: оба ведут к одному серверу и рвутся одновременно.

Альтернативы. (а) Проверять соединения методами без контекста (`Ready() error`) — отвергнуто: для PostgreSQL нужен `Ping(ctx)`, в wiring появились бы обёртки ради единой сигнатуры. (б) Параллельный запуск проверок — отвергнуто: три-четыре дешёвые проверки не оправдывают горутины и сборку результатов. (в) Проверять готовность зависимости (её `/health/ready`) — отвергнуто: отказ одной базы объявил бы неготовными все сервисы цепочки. (г) Добавить `Ping` в интерфейсы `Storage` cases — отвергнуто: слой случаев использования не знает о проверках состояния. (д) Записывать Warn при недоступной зависимости — отвергнуто: поток записей с частотой пробы; гигиена логов — `unify-config-observability`.

### D8: проверка gRPC-зависимости и значения по умолчанию клиента

- `toolkit/pkg/port/grpc`: сервер собирается в неэкспортируемом `(*Port).newServer() *grpc.Server`, который применяет опции, регистрирует `grpc_health_v1` (`health.NewServer()` с `SetServingStatus("", SERVING)`) и затем службы приложения; `Start` использует его. Новых модулей нет — пакет `google.golang.org/grpc/health` входит в уже подключённый grpc.
- `toolkit/pkg/auth/client`: `(*AuthClient).Ready(ctx)` выполняет `Health/Check` с пустым именем службы; ошибка RPC заворачивается в новый sentinel `ErrInternal` (`pkg/errors`).
- `study_platform-ao3`: `New` всегда подставляет insecure credentials и интерцептор трассировки, опции вызывающего применяются после и перекрывают одноимённые. В production ни один вызов не передаёт опций, поведение сервисов не меняется; в тестах с bufconn достаточно передать диалер.
- Поглощение `ao3` в этот change обосновано: правка в том же файле и на том же шве, что `Ready`; отдельный fast-track конфликтовал бы с kkk.2 по строкам.

Альтернатива: проверять transport через `ClientConn.GetState()` — отвергнута: до первого RPC соединение в состоянии `Idle`, потребовалось бы управлять подключением; health-проверка стандартна и не требует нового протокола в `auth.proto`.

### D9: порт проверок состояния notificationhub

- У notificationhub нет HTTP-порта. Wiring создаёт `httpport.Port` без бизнес-маршрутов, с проверкой `nats`, и добавляет его в `BaseApplication` отдельным портом.
- Ключи в `deployment/notificationhub.yaml` по образцу остальных сервисов: `notificationhub.http.health.port: :8060`, `notificationhub.http.health.timeout: 5s`; геттеры `GetHealthPort`, `GetHealthTimeout` в `notificationhub/internal/adapter/config`.
- В compose порт публикуется только на `127.0.0.1:8060` хоста — для L2-тестов и ручной проверки; в сеть стенда — как все остальные.

Альтернативы. (а) Процессный `healthcheck` (`pidof`) без HTTP — отвергнут: единственный сервис без наблюдаемой готовности, особый случай в compose и в спеке. (б) Полноценный публичный HTTP-порт notificationhub — отвергнут: у сервиса нет HTTP-контракта; слушатель только для проверок состояния не даёт новой поверхности.

### D10: оркестрация — миграции, healthcheck, taskfile, CI

**Compose.**

- Сервис `postgres-migrate`: образ `migrate/migrate:v4.17.1` (entrypoint образа — `migrate`), `depends_on: postgres: service_healthy`, каталоги миграций монтируются read-only, `entrypoint` заменяется на `/bin/sh -c`, команда применяет наборы в порядке taskfile — question (`x-migrations-table=kvs_migrations`), затем auth (`x-migrations-table=auth_migrations`); хост в DSN — `postgres:5432`; `restart: "no"`; профили `services`, `l1`, `l2`.
- `question_app` и `auth_app` получают `depends_on: postgres-migrate: condition: service_completed_successfully`. reporting и notificationhub базу не используют и от мигратора не зависят.
- `auth_app` дополнительно получает `depends_on: nats: service_healthy`: сервис соединяется с NATS при старте и без этого перезапускается рестарт-политикой до готовности брокера.
- `healthcheck` четырёх приложений: `wget -q -O /dev/null http://127.0.0.1:<порт>/health/ready`, `interval: 10s`, `timeout: 5s`, `retries: 3`, `start_period: 15s`; порты — 8090 (auth), 8080 (question), 8070 (reporting), 8060 (notificationhub). Проверено на игрушечном стенде (Compose v5.6.1): упавший одноразовый сервис даёт ненулевой код `up --wait` даже без зависимых; зависимый не стартует; `healthcheck` без `start_period` успевает объявить приложение unhealthy во время старта.

**taskfile.**

- `services:run`, `services:restart`, `l1_test`, `l2_test`: `docker compose … up -d --wait --wait-timeout 120` вместо `up -d` с последующим `task postgres:migrate:up`. Задачи `postgres:migrate:*` остаются для запуска миграций на хосте без compose.
- Алиасы: `grpc:generate` → `aliases: [proto]`, `swag_gen` → `aliases: [swagger]` — имена, на которые ссылается `AGENTS.md:132`.

**CI.**

- Job `test-l2`: `docker compose --profile l2 up -d --wait --wait-timeout 120`, вызов `task postgres:migrate:up` убирается. Шаг `Install migrate` в `setup-environment` удаляется: ни один job не вызывает мигратор на хосте. Правка CI — отдельный коммит.

Альтернативы. (а) Два сервиса миграций (question, auth) без оболочки — отвергнуто: вдвое больше yaml ради того же порядка. (б) `down` в compose-миграторе — не добавляется: откат остаётся задачей taskfile (`study_platform-87l` — про мигратор NATS). (в) `depends_on` приложений друг на друга (`question_app` → `auth_app`) — не добавляется: готовность question сама отражает доступность auth, а зависимость контейнеров усложнила бы перезапуски.

### D11: документация и ADR

| Файл | Что меняется | Задача |
|---|---|---|
| `AGENTS.md` | убирается «Known debt: `uuid` …» (строка 146); правило импортов дополняется изоляцией `port`/`adapter` (З3); строка про coverage заменяется на измеренное состояние и ссылку на `harden-tests`; в Architecture добавляется одна строка о проверках состояния | 2.6, 6.1 |
| `readme.md` | Go 1.27 вместо 1.25 (строка 83); раздел «Тестирование»: L1 — контейнеры PostgreSQL и NATS, миграции применяет сервис compose; «Быстрый старт»: стенд ждёт готовности, адреса проверок состояния; снята пометка «(в разработке)» с CQRS (строка 121) | 6.2 |
| `CLAUDE.md` | удаляются заглушки `_Add …_` (строки 65–81); файл остаётся указателем на `AGENTS.md` | 6.3 |
| `question/docs/DEVELOPMENT.md` | установка `mockgen` (строка 25) | 1.4 |
| `question/docs/DEPLOYMENT.md` | раздел «Health Check» (строки 323–331): вместо `curl …/kvs/v1/topics` — `/health/live`, `/health/ready` | 5.8 |
| `docs/adr/service-health.md` (новый, каталог создаётся этим файлом) | контекст, решение (D6–D9, healthcheck по готовности), последствия | 4.8 |

ADR один — по проверкам состояния: это решение уровня системы, которому обязаны следовать новые сервисы. Правила depguard живут в `AGENTS.md` (дублировать их в ADR не нужно), замена библиотеки моков и миграции в compose — решения о зависимостях и среде разработки, фиксируются здесь.

Полная замена остальных разделов документации — `rewrite-docs`.

## Трассировка

Сокращения: `SH` — `specs/service-health/spec.md`, `PR` — `proposal.md`, раздел What Changes. Пункты tooling спекой не покрываются — их трассировка идёт к брифу `study_platform-kkk.2` и `PR` (прецедент: `harden-tests`, `skip_specs`).

| Требование / сценарий | Решение | Задачи |
|---|---|---|
| SH «Liveness»: «Процесс запущен», «Зависимость недоступна» | D6 | 4.1, 4.2, 5.1–5.3, 5.5, 6.2 |
| SH «Liveness»: «Бизнес-маршруты остаются защищены» | D6 (обработчик верхнего уровня) | 4.1, 4.2 |
| SH «Readiness»: «Все проверки успешны», «Часть зависимостей недоступна», «Проверка не завершается в срок» | D7 (бюджет, сбор имён) | 4.1, 4.2 |
| SH «Readiness»: «База данных недоступна», «Брокер недоступен», «Сервис-зависимость не отвечает», «Зависимость восстановилась» | D7 (таблица проверок), D8, D9 | 4.1–4.7, 5.1–5.3 |
| SH «Состав проверок готовности»: «Отказ зависимости не распространяется каскадом» | D7 (живость зависимости) | 5.1, 5.2 |
| SH «Проверка gRPC-зависимости»: оба сценария | D8 | 4.1, 4.5 |
| SH «Оркестрация использует готовность»: «Старт стенда», «Контейнер приложения unhealthy» | D10 (healthcheck, `--wait`) | 5.1, 5.5, 5.6, 7.1 |
| SH «Миграции до старта приложений» | D10 (сервис `postgres-migrate`, `depends_on`) | 5.1, 5.4, 7.2 |
| PR: depguard, границы слоёв | D1, D2 | 2.1–2.6 |
| PR: моки | D3 | 1.1–1.4 |
| PR: мёртвый код и ошибки | D4, D8 (`ao3`) | 3.1–3.4, 4.5 |
| PR: переименования | D5 | 3.1, 3.3, 3.4 |
| PR: документация и taskfile | D10 (алиасы), D11 | 2.6, 4.8, 5.6, 5.8, 6.1–6.4 |

## Границы слоёв

Направление зависимостей не меняется: `entities` ← `cases` ← `ports` / `adapters`; wiring — в `pkg/application`. Проверки состояния — инфраструктура toolkit: домен и cases их не знают.

| Пакет | Слой | Изменение | Импорты |
|---|---|---|---|
| `toolkit/pkg/httpx` | toolkit | запись ответов состояния | stdlib |
| `toolkit/pkg/port/http` | toolkit | `handler()`, `WithReadinessCheck` | без новых |
| `toolkit/pkg/port/grpc` | toolkit | `newServer()`, служба здоровья | `google.golang.org/grpc/health`, `…/health/grpc_health_v1` (тот же модуль) |
| `toolkit/pkg/port/nats`, `toolkit/pkg/broker/nats/publisher` | toolkit | `Ready` | без новых |
| `toolkit/pkg/auth/client`, `toolkit/pkg/question/client` | toolkit | `Ready`, значения по умолчанию | `pkg/errors`, `…/health/grpc_health_v1` |
| `auth/internal/adapter/storage/postgres`, `question/…/storage/postgres` | adapter | `Ready`; удаление мёртвого | как сегодня |
| `question/…/introspector/auth_service`, `reporting/…/auth_service`, `reporting/…/question_service` | adapter | пересылающий `Ready` | без новых |
| `auth/internal/adapter/introspector` | adapter | импорт интерфейса | `auth/internal/port` → `auth/internal/cases` |
| `auth/internal/port/http/public`, `auth/internal/port/grpc/private` | port | тип параметра `WithFactory` | `auth/internal/cases` вместо `auth/internal/port` |
| `auth/internal/cases` | cases | интерфейс `CommandFactory` | без новых |
| `question/internal/adapter/storage/postgres` | adapter | удаление пустого импорта | без `port/http/public` |
| `reporting/internal/entities` | entities | `ErrReportingServiceStopped` | без новых |
| `notificationhub/internal/adapter/config` | adapter | геттеры порта проверок состояния | без новых |
| `*/pkg/application` | wiring | регистрация проверок; порт notificationhub | конкретные адаптеры, toolkit |

После D1 `adapter` больше не импортирует `port` ни в одном сервисе. Обобщения для двух и более сервисов (обработчики, `Ready` клиентов и портов) живут в `toolkit`; проверочные функции каждого сервиса — только в его wiring.

## Доменная модель

Доменная модель не меняется: проверки состояния — свойство процесса и его соединений, а не предметной области. Касаются домена только удаления и переименования без изменения поведения:

- **question, `Session` (машина состояний)**: инвариант «сессия сохраняется только в состояниях `active` и `completed`» прежде выражался недостижимой веткой записи `init state`; теперь `StoreSession` возвращает `ErrInvalidState` для остальных состояний. `InitSessionState` остаётся начальным состоянием сессии в памяти.
- **question, `UserAnswer`**: `ErrUnprocessibleEntity` → `ErrUnprocessableEntity`, смысл и текст сообщения неизменны, кроме орфографии.
- **reporting, `ReportingService`**: sentinel остановленного сервиса переезжает в `entities`; инвариант «операции после `Stop` возвращают ошибку» не меняется.
- Удаляемые константы (`DefaultTopicTimeLimit`, `HTTPFormat`, `TitlePrefix`, `SessionFinishedEventType`, `auth` `DefaultTopicLimit`) не участвовали ни в одном инварианте.

## Модель ошибок

Новые sentinel в `entities`: `reporting.ErrReportingServiceStopped` (перенос). Toolkit: `authclient.ErrInternal` (новый), остальные проверки используют существующие sentinel своих пакетов.

| Слой | Ошибка | Источник | Транспорт |
|---|---|---|---|
| toolkit | `httpport.ErrInvalidParam` | `WithReadinessCheck` с пустым именем или `nil`-проверкой | ошибка `NewPort` на старте |
| adapter (auth, question) | `entities.ErrInternal` | `postgres.Storage.Ready`: `Ping` не прошёл | только факт ошибки → имя в `dependencies` |
| toolkit | `publisher.ErrInternal`, `natsport.ErrInternal` | `Ready`: соединение не установлено | то же |
| toolkit | `authclient.ErrInternal`, `questionclient.ErrInternal` | `Ready`: health-check или HTTP-запрос не прошёл | то же |
| toolkit | — | `/health/ready` при любой неуспешной проверке | 503 `{"status":"degraded","dependencies":[…]}` без текстов ошибок |
| question | `entities.ErrInvalidState` | `StoreSession` для состояния вне `active`/`completed` | как раньше для ошибок хранилища |

- Все обёртки — `github.com/pkg/errors` с сохранением цепочки. Тексты ошибок проверок наружу не отдаются и не логируются: ответ называет только зависимость.
- Тела ответов проверок состояния — не единый HTTP-envelope (`{"status_code",…,"err_msg"}`): они описаны спекой `service-health` и при введении единого envelope (`unify-contracts`) остаются вне его.

## Швы для тестов

Существующие сигнатуры не меняются, если не указано иное. Скелет с `panic("not implemented")` нужен для новых сигнатур: `httpport.WithReadinessCheck`, `(*httpport.Port).handler`, `(*grpcport.Port).newServer`, `Ready` у `authclient.AuthClient`, `questionclient.Client`, `publisher.Publisher`, `natsport.Port`, обоих `postgres.Storage`. Остаточные скелеты ловит гейт оркестратора (`grep`).

**Изолированные (toolkit)**

| Сценарий | Шов | Наблюдаемое |
|---|---|---|
| SH «Liveness»: «Процесс запущен»; «Все проверки успешны» | `package http`; `NewPort(Config{Addr: "127.0.0.1:0", Timeout: …}, WithReadinessCheck("postgres", ok))`; `p.handler()`; `httptest.NewRequest` + `httptest.NewRecorder` | 200, тело `{"status":"ok"}`, `Content-Type: application/json`; запрос без `Authorization` |
| SH «Liveness»: «Бизнес-маршруты остаются защищены» | тот же шов; `WithMiddleware` с middleware, отвечающим 401 на всё; бизнес-маршрут через `WithRoutes` | `/health/live` — 200; бизнес-маршрут — 401. Тест зелёный до правки: охраняет то, что регистрация проверок не обходит middleware. Снимать нельзя |
| SH «Readiness»: «База данных недоступна» и др. — под любым именем | `WithReadinessCheck("postgres", failing)`, `("nats", ok)` | 503, тело `{"status":"degraded","dependencies":["postgres"]}` |
| SH «Readiness»: «Часть зависимостей недоступна» | три проверки, две падают | `dependencies` перечисляет ровно две, в порядке регистрации |
| SH «Readiness»: «Проверка не завершается в срок» | `Timeout: 200ms`; проверка ждёт `<-ctx.Done()` и возвращает `ctx.Err()` | 503 с именем зависимости, ответ получен раньше 200 мс |
| SH «Liveness»: «Зависимость недоступна» (уровень обработчика) | `/health/live` при падающей проверке | 200: liveness проверки не запускает |
| SH «Проверка gRPC-зависимости»: «gRPC-порт запущен» | `package grpc`; `NewPort(Config{Addr: "127.0.0.1:0"}, WithRegister(заглушка)); p.newServer()`; `bufconn.Listen`; клиент `grpc.NewClient("passthrough:///bufnet", grpc.WithContextDialer(…), grpc.WithTransportCredentials(insecure.NewCredentials()))` | `Health/Check` → `SERVING`; зарегистрированная служба доступна |
| SH «Проверка gRPC-зависимости»: оба сценария, и `ao3` | `authclient.New("passthrough:///bufnet", grpc.WithContextDialer(…))` — без credentials; три состояния сервера на bufconn: с зарегистрированной службой здоровья; слушатель закрыт (сервис остановлен); служба здоровья не зарегистрирована | первое — `nil`; два других — ошибка, `errors.Is` до `authclient.ErrInternal`. Успех без переданных credentials доказывает `ao3` |
| SH «Readiness»: зависимость `question` | `questionclient.New(httptest.Server(…).URL)` | 200 — `nil`; 503 и закрытый сервер — ошибка, `errors.Is` до `questionclient.ErrInternal` |
| `natsport.Port.Ready` до `Start` | `NewPort(cfg, WithHandler(…))` без инфраструктуры | ошибка |

**L1 (`KVS_TEST_L1`, стенд: `TEST_PG_CONN`, `TEST_NATS_CONN`)**

| Сценарий | Шов | Наблюдаемое |
|---|---|---|
| SH «Readiness»: `postgres` | auth и question: `makeDB(t)`; `Ready(ctx)`; затем `Close()` и снова `Ready` | `nil`; после закрытия пула — ошибка |
| SH «Readiness»: `nats` (публикатор) | `package publisher`; `NewPublisher(natsUrl)`; изнутри пакета: `&Publisher{conn: nc}` с соединением, закрытым через `nc.Close()` | `nil`; закрытое соединение — ошибка |
| SH «Readiness»: `nats` (порт потребителя) | `package nats` (`toolkit/pkg/port/nats`); `&Port{nc: nc}` с живым и закрытым соединением | `nil`; ошибка |

**L2 (`KVS_TEST_L2`, `test/l2/health_l2_test.go`)** — выполняются на хосте стенда, docker доступен, тесты последовательные. Адреса: auth `http://localhost:8090`, question `http://localhost:8080` и `http://localhost:8081`, reporting `http://localhost:8070`, notificationhub `http://localhost:8060`. Управление зависимостью — `docker compose --profile l2 stop|start <сервис>` с рабочим каталогом — корнем репозитория (иначе compose возьмёт другое имя проекта); восстановление — в `t.Cleanup`. Учётные данные не нужны.

| Сценарий | Действие | Наблюдаемое |
|---|---|---|
| SH «Liveness»: «Процесс запущен»; «Readiness»: «Все проверки успешны» | без подготовки | пять адресов: 200 и тела по спеке |
| SH «Readiness»: «База данных недоступна»; «Отказ зависимости не распространяется каскадом» | `stop postgres` | auth, question — 503 с `postgres`; reporting — 200. После `start postgres` — 200 везде («Зависимость восстановилась») |
| SH «Readiness»: «Брокер недоступен»; SH «Liveness»: «Зависимость недоступна» | `stop nats` | все четыре сервиса: `/health/ready` — 503 с `nats`, `/health/live` — 200 |
| SH «Оркестрация»: «Контейнер приложения unhealthy» | в том же тесте: `docker inspect --format '{{.State.Health.Status}}'` контейнера `auth_app` | `unhealthy` за ограниченное время (не более 60 с), контейнер запущен |
| SH «Readiness»: «Сервис-зависимость не отвечает» | `stop auth_app`; `stop question_app` | question, reporting — 503 с `auth`; reporting — 503 с `question` |
| SH «Оркестрация»: «Старт стенда»; «Миграции применены до старта приложений» | без подготовки: `docker inspect` контейнеров | четыре приложения `healthy`; `State.ExitCode == 0` у `postgres-migrate`; его `State.FinishedAt` не позже `State.StartedAt` `auth_app` и `question_app` |

- Ожидание состояний — поллинг с дедлайном (30 с на деградацию, 60 с на восстановление), без фиксированных `sleep`.
- Тест «Старт стенда» и проверки `question`/`auth`-зависимостей красные до wiring: `/health/*` отвечает 404.
- Пересылающие `Ready` адаптеров отдельными тестами не покрываются: одна строка делегирования, проводка проверяется L2.
- `nats.event_timeout` и остальные удаления D4 тестов не имеют: удаляется то, что ни один тест не достигает. `TestStorage_GetSession` (L1, question) тестировщик правит: убирает запись и чтение сессии в состоянии `init state` (строки 87–92). После правки тест зелёный и до, и после удаления ветки — он не фиксирует новое поведение.
- Сценарий «Миграции до старта приложений» при ошибке миграции автоматическим тестом не покрывается: потребовал бы пересоздания стенда внутри прогона. Проверяется командой в задаче 7.2 с записью результата.

**Tooling** (depguard, моки, мигратор, taskfile, CI) — юнит-тестов нет: проверяется командами в задачах групп 1, 2, 5 и 7.

## Паттерны

Новых паттернов нет — одобрение владельца не требуется.

| Паттерн | Применение |
|---|---|
| options | `httpport.WithReadinessCheck` — тот же приём, что `WithRoutes`, `WithMiddleware`; `CommandFactoryOption` — без изменений |
| command, factory | auth: `CommandFactory` меняет пакет и видимость структуры, роль прежняя |
| chain of responsibility | нотификаторы notificationhub — не затрагивается |

ADR — `docs/adr/service-health.md` (D11).

## Risks / Trade-offs

- **Имена зависимостей видны без аутентификации** → проверка состояния отвечает без токена на каждом HTTP-порту, включая публикуемые compose на хост (как и прежде); имена родовые (`postgres`, `nats`, `auth`, `question`), без адресов и текстов ошибок.
- **`up --wait` ждёт готовности, а не запуска** → при недоступной зависимости команда стенда падает по таймауту (`--wait-timeout 120`) вместо старта «наполовину»; это цель change, а не побочный эффект. `start_period` обязателен: без него приложение объявляется unhealthy до того, как успеет соединиться (проверено).
- **`auth_app` без `depends_on: nats`** перезапускался рестарт-политикой до готовности брокера → зависимость добавлена (D10).
- **Compose-мигратор дублирует задачи taskfile** → осознанно: compose — для стенда и CI, taskfile — для хоста без compose.
- **Новый внешний образ в compose** → версия закреплена (`v4.17.1`, совпадает с сегодняшней установкой в CI); одобрение — О2.
- **Depguard закрепляет правила срезом на сегодня** → change, расширяющий правила импортов (например, `toolkit/pkg/accessor` для cases в `complete-authorization`), обязан править `.golangci.yml` и `AGENTS.md` одной правкой.
- **Ключ `nats.event_timeout` удаляется и возвращается** → `question-session-domain` вернёт его для outbox; удаление сейчас убирает мёртвый ключ из четырёх конфигов.
- **L2-тесты останавливают и поднимают контейнеры стенда** → последовательно, восстановление в `t.Cleanup`, дедлайны вместо `sleep`; удлиняют job L2, по оценке, на полторы минуты. Флак по правилу владельца разбирается, а не изолируется.
- **`StoreSession` возвращает ошибку для `init state`** → в production недостижимо (`SetQuestions` до сохранения); чтение старых строк остаётся.
- **Замена моков затрагивает 23 тестовых файла, переименование `CovertToFormat` — ещё три теста reporting** → правки тестов выполняет тестировщик до реализации; порядок групп 1 → 3 исключает конфликты.
- **Верхний обработчик не меняет поведение chi для бизнес-маршрутов** → `//`, `/./` в путях обрабатываются chi как прежде; проверяется L2.

## Migration Plan

Миграций данных и смены контрактов нет. Откат — revert. Для разработчика меняется старт стенда: `task services:run` ждёт готовности (до двух минут), `migrate` на хосте больше не требуется для стенда, `mockgen` ставится командой из `question/docs/DEVELOPMENT.md`.

## Open Questions

Нет.
