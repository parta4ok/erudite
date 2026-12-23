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

**Запуск и соединения.** `BaseApplication` стартует все порты (`port.BasePort`: `Start`, `Stop`) параллельно через `WithPort` и завершает процесс при ошибке любого порта. NATS-публикатор toolkit (`broker/nats/publisher`) соединяется в конструкторе, но хранит только `JetStreamContext`; порт потребителя (`port/nats`) хранит `*nats.Conn` и соединяется в `Start`. Хранилища создают пул через `pgxpool.New`, который не устанавливает соединение до первого запроса. auth подключает NATS-публикатор на старте (`auth/pkg/application/application.go:71–81, 227–237`), но `auth_app` в compose зависит только от `postgres`.

**Зависимости сервисов по wiring** (уточнено по коду; в черновике от 08.12 были указаны не все):

| Сервис | Зависимости | Бизнес-порты |
|---|---|---|
| auth | PostgreSQL, NATS (публикатор события динамической регистрации) | HTTP `:8090`, gRPC `:8091` |
| question | PostgreSQL, NATS (публикатор), gRPC auth (интроспекция) | HTTP `:8080`, HTTP `:8081` |
| reporting | NATS (потребитель и публикатор), gRPC auth, HTTP question (приватный порт) | HTTP `:8070` |
| notificationhub | NATS (потребитель) | нет |

**Стенд.** У контейнеров приложений нет `healthcheck`; образы собираются на `golang:1.27-alpine` (без патч-версии) и `alpine:latest` — пять `FROM alpine:latest` в двух dockerfile (BusyBox `wget` доступен: проверено — 200 даёт код 0, ошибка HTTP и отказ соединения — код 1). Адреса хостов захардкожены (`localhost:8090`, `:8080`, `:8070`), L2-тесты выполняются на хосте, где доступен `docker compose`. У `postgres` нет именованного тома: данные живут в анонимном томе, и `docker compose down` отдаёт новую пустую базу.

**Параллельность L2.** В `test/l2` 18 из 22 тестов верхнего уровня вызывают `t.Parallel()` — все 5 в `auth_l2_test.go` и 13 из 17 в `question_l2_test.go`; последовательны `TestUserDeletion`, `TestErrorCases`, `TestConcurrentRequests`, `TestUpdateUser`. Go доигрывает последовательные тесты верхнего уровня до конца, прежде чем продолжить приостановленные параллельные, поэтому тесты, останавливающие контейнеры, безопасны, только пока сами не вызывают `t.Parallel()` (включая подтесты).

**Правило Compose для одноразовых сервисов.** Под `up --wait` завершившийся одноразовый сервис, на который никто не ссылается через `depends_on … service_completed_successfully`, считается ошибкой ожидания (проверено на реальном стенде, Compose v5.6.1: 3 из 3 прогонов в профиле `l1` — код 1 при здоровых `postgres`, `nats`, `jaeger` и `Exit (0)` у обоих миграторов). Поэтому в профиле без приложений `up --wait` получает список инфраструктуры, а миграторы запускаются отдельными `run --rm`.

**Моки.** 27 директив `//go:generate mockgen` в режиме `-source` вызывают бинарник из `PATH`; пути библиотеки в директивах нет.

## Goals / Non-Goals

**Goals:**

- Правила импортов падают в CI, а не всплывают в ревью; исправленные нарушения защищены от повторения.
- Процесс и его зависимости различимы снаружи; стенд стартует в порядке «инфраструктура → миграции → приложения» и сообщает о неготовности.
- Моки генерируются сопровождаемой библиотекой; регенерация воспроизводима.
- Мёртвый код и опечатки убраны до масштабных changes, чтобы их диффы не смешивались с механическими правками.
- Документация правил не содержит утверждений, которых нет в коде.

**Non-Goals** (закреплены за другими change программы):

- изменение бизнес-поведения, контрактов HTTP/gRPC/событий, схемы конфигурации, кроме ключей порта состояния каждого сервиса и адресов проверок состояния зависимостей (`unify-config-observability`);
- coverage-гейт, изоляция и структура L2 (`harden-tests`);
- полная актуализация `question/docs`, `docs/**` (`rewrite-docs`);
- обратная сторона мигратора NATS (`study_platform-87l`), секреты в CI action (`study_platform-7dp`);
- непривилегированный пользователь в `dockerfile` (`study_platform-mp3`, оценка — в отчёте архитектора);
- дефект `toolkit/pkg/auth/client.New` (`study_platform-ao3`) — отдельный fast-track.

## Решения владельца

Решения приняты 2026-12-21 — комментарии «РЕШЕНИЯ ВЛАДЕЛЬЦА» в задаче `study_platform-kkk.2`. Артефакты написаны под них; форма вопроса снята.

| № | Вопрос | Решение (одобрено 2026-12-21) | Где в дизайне |
|---|---|---|---|
| О1 | Новая зависимость `go.uber.org/mock` вместо `github.com/golang/mock`. | Принята. В `go.mod` одна строка заменяется другой (`github.com/golang/mock v1.6.0` → `go.uber.org/mock v0.6.0`), косвенных зависимостей не добавляется; регенерация 27 моков проверена на копии и воспроизводима. | D3, задачи 1.2, 1.3 |
| О2 | Новый внешний артефакт: образ `migrate/migrate:v4.17.1` в compose. | Разрешён. Та же версия, что CI устанавливает на хост сегодня; тег закреплён, `linux/amd64` и `linux/arm64` есть. | D10, задачи 5.3, 5.5, 5.6, 7.2 |
| З1 | У notificationhub нет HTTP-порта: проверкам состояния нужен отдельный слушатель. | Вариант А — HTTP-слушатель. Механизм единый для всех сервисов и живёт в toolkit: отдельный порт через отдельный интерфейс, а не особый случай notificationhub. gRPC-проверка здоровья не вводится. | D6–D8, задачи 4.1–4.5, 5.1, 5.2, 5.4 |
| З2 | Какую проверку использует `healthcheck` контейнера. | `/health/ready`: «здоров» означает «готов»; `up --wait` становится барьером готовности. | D10, задача 5.4 |
| З3 | Кодировать ли в depguard изоляцию `port` и `adapter` друг от друга. | Кодировать в обе стороны; известные нарушения исправляются; правило — в `AGENTS.md`. | D1, D2, задачи 2.3, 2.4, 2.6 |
| З4 | Образы собираются на `alpine:latest` и работают от root. | Теги базовых образов фиксируются конкретными версиями в рамках этого change и впоследствии бампятся периодически, как остальные зависимости; порядок обновления — в `AGENTS.md`. «Не от root» — отдельная задача `study_platform-mp3`. | D9, задачи 5.7, 6.1 |

Дизайн механизма проверок состояния по З1 владелец рассмотривает на гейте спеки.

**Утверждение спеки (гейт владельца):** ______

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

- После удаления ветки `InitState` состояния, отличные от `ActiveState` и `CompletedState`, получают в `StoreSession` явный ответ `ErrInvalidState` вместо недостижимой записи. Новое поведение фиксируется тестом: L1-тест `StoreSession` с сессией в `init state` ожидает `ErrInvalidState` — красный до удаления ветки, зелёный после (раздел «Швы для тестов»). Ветка чтения `InitState` в `recoverSession` (`storage.go:383–398`) остаётся: терпит строки, оставшиеся от старых версий, и будет пересмотрена вместе с восстановлением сессий в `question-session-domain`.
- `ErrReportingServiceStopped` переносится в `reporting/internal/entities/errors.go` с тем же текстом; `errors.Is` не меняется.
- Перекрёстные ссылки: `question-session-domain` (outbox) снова использует ключ `nats.event_timeout` для question и добавит его заново; `reporting-notification-resilience` (задача 3.3) упоминает `TitlePrefix` — при планировании того change ссылку убрать.

**Сверка удалений** (проверки задач 3.2 и 3.5). Пять имён по решению самой таблицы остаются в других местах, поэтому «пусто везде» для них ложно; область указана для каждого. Форма поиска: `grep -rn --include='*.go' --exclude-dir=openspec --exclude-dir=.git '<имя>' <область>`.

| Что | Где пусто | Что остаётся по решению D4 |
|---|---|---|
| `DefaultTopicTimeLimit`, `HTTPFormat`, `SessionFinishedEventType`, `TitlePrefix`, `GetEventTimeout`, `makeInitStateSessionQuery` | во всём репозитории | — |
| `generator/unix_time` (каталог и импорт) | каталог отсутствует: `test ! -d question/internal/adapter/generator/unix_time`. grep по имени проверкой не служит: пакет называется `unixtime`, `unix_time` в `*.go` нет ни одного и до удаления | — |
| `UserClaimsDTO` | `auth/pkg/` | одноимённый тип `auth/internal/adapter/jwt_provider/provider.go` |
| `DefaultTopicLimit` | `auth/` | константа question (`storage.go`) |
| `GetNatsSubject` | `auth/` | геттеры question, reporting, notificationhub |
| `GetAuthConn` | `notificationhub/` | геттеры question, reporting |
| `ErrReportingServiceStopped` | `grep -rn 'ErrReportingServiceStopped = ' reporting/` — ровно одна строка, в `reporting/internal/entities/` | три использования в `reporting/internal/cases/` |
| `nats.event_timeout` | `grep -rn event_timeout deployment/` — пусто | — |
| `nats.subject` в auth | `grep -n 'subject:' deployment/auth.yaml` — пусто | ключи `nats.subject` остальных сервисов |
| `auth_service.address` в notificationhub | `grep -n auth_service deployment/notificationhub.yaml` — пусто: блок состоял из одного ключа | `auth_service` в question и reporting |
| проверки `pgx.ErrNoRows` после `Query` | `grep -c 'pgx.ErrNoRows'`: `auth/…/storage.go` — 4 (сейчас 7), `question/…/storage.go` — 2 (сейчас 5) | проверки после `QueryRow(...).Scan` |

Имена «Было» из D5 (идентификаторы, сообщения, пакеты, тестовый код) после задачи 3.4 той же командой пусты во всём `.go`-коде. Вне `.go` остаётся `docs/question/docs.md:173–241` с `qestions` — документация, её полная замена — `rewrite-docs`.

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

Перекрёстная ссылка на `ErrUnprocessibleEntity`: в этом change правится только question (`question/internal/entities/errors.go:9`, `user_answer.go:12`). Соседние changes используют имя с опечаткой: `complete-authorization` (`tasks.md:20, 23`) заводит в auth новую sentinel `ErrUnprocessibleEntity`; `unify-contracts` (`design.md:17`, `tasks.md:9`) маппит `ErrUnprocessibleEntity` → 422. Оба правятся в своих change — при их планировании имена заменяются на `ErrUnprocessableEntity`, иначе в единой таблице маппинга окажутся два имени одного понятия.

### D6: порт состояния — отдельный слушатель у каждого сервиса

Механизм один для всех четырёх сервисов и живёт в toolkit — пакет `toolkit/pkg/port/health`. Notificationhub не особый случай: его порт состояния такой же, как у остальных, просто рядом нет бизнес-портов.

**Шов между портом и сервисом** — именованная проверка; отдельного интерфейса проверок нет:

```go
// Check — именованная проверка зависимости: непустая ошибка — зависимость недоступна.
type Check struct {
	Name  string
	Check func(ctx context.Context) error
}

type Config struct {
	Addr    string        // :8060
	Timeout time.Duration // 5s
}

func New(cfg Config, checks ...Check) (*Port, error) // пустой Addr, Timeout <= 0, пустое имя или nil-функция проверки — ErrInvalidParam
func (p *Port) Start(ctx context.Context) error
func (p *Port) Stop(ctx context.Context) error
```

- `Port` реализует `port.BasePort` и подключается через `WithPort`, как остальные порты: `BaseApplication` стартует и останавливает его вместе с бизнес-портами. Этим же отдельным интерфейсом проведено решение владельца З1 «отдельный порт через отдельный интерфейс».
- `New` валидирует конфигурацию и проверки: пустое имя или `nil`-функция — `health.ErrInvalidParam`: ошибка wiring видна на старте, а не в первом ответе 503. Ноль проверок допустимо — сервис без зависимостей всегда готов.
- Отдельный `http.Server` на `Config.Addr`; таймауты сервера равны `Config.Timeout`, как в `port/http`. `http.Server` и `ServeMux` создаются в `New` — роутер статичен; `Start` только слушает, `Stop` только останавливает, поле сервера после `New` не переписывается (в `port/http` запись `p.server` в `Start` не синхронизирована с чтением в `Stop` — новый порт этого не повторяет). Роутер — стандартный `http.ServeMux` с двумя шаблонами, `GET /health/live` и `GET /health/ready`: иной метод — 405, иной путь — 404.
- `GET /health/live` — 200 и `{"status":"ok"}`; отвечает сам порт, проверки не выполняются.
- `GET /health/ready` — проверки выполняются последовательно, в порядке объявления, все до конца, под одним контекстом с бюджетом `Config.Timeout / 2`: ни одной ошибки — 200 и `{"status":"ok"}`, иначе 503 и `{"status":"degraded","dependencies":[…]}` с именами неудачных проверок в порядке объявления. Оба ответа — с `Content-Type: application/json`. Бюджет вдвое меньше `WriteTimeout` сервера, чтобы ответ 503 успел записаться и при зависшей проверке.
- Рендер тел — неэкспортируемый внутри пакета; `httpx` не меняется.
- Без middleware: проба отвечает без токена и не создаёт спан трассировки. Обработчик не логирует: проба приходит каждые 10 секунд и повторяла бы в лог то, что видно в ответе и в статусе контейнера.

**Подключение сервиса** — одинаково во всех четырёх `pkg/application`: один порт на сервис, независимо от числа бизнес-портов.

```go
healthPort, err := health.New(
	health.Config{Addr: app.cfg.GetHealthPort(), Timeout: app.cfg.GetHealthTimeout()},
	health.Check{Name: "postgres", Check: storage.Ready},
	…,
)
baseApp.WithPort(healthPort)
```

**Конфигурация** — одинаковые ключи в четырёх `deployment/*.yaml`: `<корень>.health.port: :8060`, `<корень>.health.timeout: 5s`, где `<корень>` — тот же префикс, что у портов сервиса (`auth`, `kvs`, `reporting`, `notificationhub`); геттеры `GetHealthPort`, `GetHealthTimeout` в `internal/adapter/config` каждого сервиса, по образцу `GetPublicPort` и `GetPublicTimeout` остальных сервисов.

**Что видно снаружи.**

| Где | Адрес |
|---|---|
| сеть compose — для проверок зависимостей | `auth_app:8060`, `question_app:8060`, `reporting_app:8060`, `notificationhub_app:8060` |
| хост, только loopback — L2-тесты и ручная проверка | `127.0.0.1:8060` — auth, `:8061` — question, `:8062` — reporting, `:8063` — notificationhub |
| `healthcheck` контейнера — одна строка для всех (D10) | `test: ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8060/health/ready"]`, `interval: 10s`, `timeout: 5s`, `retries: 3`, `start_period: 15s` |

Бизнес-HTTP-порты проверок состояния не отдают, и порт состояния их не меняет: `port/http` не правится. Фактические ответы на `GET /health/*` без токена определяет то, что уже стоит на порту: на порту с introspection-middleware (auth `:8090`, question `:8080`, reporting `:8070`) — 401, потому что middleware отклоняет запрос без `Authorization` раньше маршрута; на приватном порту question (`:8081`, единственный без middleware) — 404. Оба ответа — не тело проверок состояния. gRPC-порт auth (`:8091`) проверкой состояния не занимается и тестом не проверяется.

Альтернативы. (а) Проверки состояния на каждом бизнес-HTTP-порту обработчиком верхнего уровня — отвергнуто решением З1: notificationhub без HTTP-порта остаётся особым случаем, у auth и question проверки регистрируются на двух портах, пути приходится исключать из middleware. (б) Стандартная проверка здоровья gRPC (`grpc.health.v1`) — отвергнута, сравнение в таблице ниже. (в) Метод живости сервиса — отвергнут: по спеке живость не зависит от сервиса (слушатель ответил — процесс жив), единственная реализация отвечала бы «жив»; при появлении требования порт получает функцию живости параметром `New`, D7–D10 и спека не меняются. (г) `Ready` возвращает ошибку с именами недоступных — отвергнуто: нужен тип ошибки и приведение в порту; срез имён — тот же контракт без лишнего понятия. (д) Интерфейс `Checker` с конструктором `NewChecker` и `New(cfg, checker)` — отвергнут после критики раунда 2: единственная реализация жила бы в том же пакете, единственный потребитель — сам порт, все тестовые швы собираются из `Check`; ради него — второй конструктор с ошибкой, ветка `nil`-`Checker` в `New`, строка в модели ошибок и отдельное понятие в API toolkit, которое ADR объявляет образцом для новых сервисов. Потребителя второй реализации нет. (е) Тест сценария «Бизнес-порт не отдаёт проверки состояния» с валидным токеном (404 на всех четырёх портах) — отвергнут: ему нужны учётные данные и готовый auth, то есть зависимость от восстановленных контейнеров в тесте, который их не останавливает. Запрос без токена проверяет требование целиком — проверки состояния не получить на бизнес-порту без аутентификации; чего он не различает — обработчик, поставленный за middleware, — дешевле этой разницы.

| Критерий | Порт состояния HTTP (решение) | Проверка здоровья gRPC |
|---|---|---|
| Новый слушатель | HTTP — у notificationhub, единственного без HTTP-порта | gRPC — у question, reporting и notificationhub: gRPC-порт есть только у auth |
| Проба в контейнере | BusyBox `wget`, уже есть в alpine | gRPC-клиент: в alpine его нет, в каждый образ нужно класть `grpc-health-probe` |
| Ответ готовности | `dependencies` — имена недоступных зависимостей | статус службы; имён зависимостей нет |
| Проверка зависимостей | `GET /health/live` зависимости, обычный HTTP-клиент | `Health/Check`, gRPC-клиент; восстановление после простоя ограничено backoff переподключения grpc-go (до 120 с) |
| Изменения в toolkit | один новый пакет | служба здоровья в `port/grpc`, `Health/Check` в клиентах, gRPC-порт в трёх сервисах |

### D7: readiness — проверки зависимостей

Таблица — по wiring сервисов (Context). Имя в таблице — имя в ответе `/health/ready`.

| Сервис | Имя | Проверка |
|---|---|---|
| auth | `postgres` | `(*postgres.Storage).Ready(ctx)` — `Pool.Ping` |
| auth | `nats` | `(*publisher.Publisher).Ready(ctx)` — соединение установлено |
| question | `postgres` | `(*postgres.Storage).Ready(ctx)` |
| question | `nats` | `(*publisher.Publisher).Ready(ctx)` |
| question | `auth` | зонд живости `auth_app:8060` (D8) |
| reporting | `nats` | `(*natsport.Port).Ready(ctx)` — соединение потребителя установлено |
| reporting | `auth` | зонд живости `auth_app:8060` |
| reporting | `question` | зонд живости `question_app:8060` |
| notificationhub | `nats` | `(*natsport.Port).Ready(ctx)` |

- `Ready(ctx) error` появляется на конкретных типах: у `(*postgres.Storage)` в auth и question, у `publisher.Publisher` (хранит `*nats.Conn` дополнительно к `JetStreamContext`), у `port/nats.Port`. Интерфейсы cases (`Storage`, `SessionStorage`) не расширяются: у cases нет потребности в `Ping`.
- Доступ к соединению синхронизирован там, где его пишет другая горутина. `port/nats.Port` соединяется в `Start`, который `BaseApplication` выполняет в своей горутине; `Ready` вызывается из обработчика порта состояния, `Stop` — из горутины остановки. Поэтому поле `nc` — `atomic.Pointer[nats.Conn]`: `Start` сохраняет соединение (`Store`), `Stop` сбрасывает (`Store(nil)`), `Ready` читает через `Load` — `nil` означает «порт не запущен» и даёт ошибку. У `publisher.Publisher` и обоих `postgres.Storage` поля записываются в конструкторе и не меняются — синхронизация не нужна.
- Wiring держит конкретные адаптеры и передаёт их методы как `Check`.
- В reporting два NATS-соединения — порта потребителя и публикатора; проверяется соединение потребителя: оба ведут к одному серверу и рвутся одновременно.

Альтернативы. (а) Проверять соединения методами без контекста (`Ready() error`) — отвергнуто: для PostgreSQL нужен `Ping(ctx)`. (б) Параллельный запуск проверок — отвергнут: две-три дешёвые проверки не оправдывают горутины и сборку результатов. (в) Проверять готовность зависимости (её `/health/ready`) — отвергнуто: отказ одной базы объявил бы неготовными все сервисы цепочки (D8). (г) Добавить `Ping` в интерфейсы `Storage` cases — отвергнуто: слой случаев использования не знает о проверках состояния. (д) Записывать Warn при недоступной зависимости — отвергнуто: поток записей с частотой проб; гигиена логов — `unify-config-observability`. (е) `sync.RWMutex` вокруг `nc` — отвергнуто: замок и две точки блокировки ради одного указателя. (ж) Оставить поле без синхронизации — «успевает записаться до первой пробы» — отвергнуто по правилу владельца: гонки защищаются, а не объясняются; `Stop` читает то же поле и сегодня без упорядочивания.

### D8: сервисная зависимость — по живости через её порт состояния

- Зонд живости в `port/health`: `NewLiveProbe(addr string) func(ctx context.Context) error` — `GET http://<addr>/health/live`, успех при коде 200; любой иной исход — ошибка с sentinel `health.ErrDependencyUnavailable`. Один запрос, без повторов; таймаут — из контекста проверки.
- Адреса — три новых ключа рядом с адресами тех же зависимостей, на верхнем уровне файла, где лежат читаемые сегодня `auth_service.address` и `question_service.address`: `auth_service.health_address: "auth_app:8060"` в `deployment/question.yaml` и `deployment/reporting.yaml`, `question_service.health_address: "question_app:8060"` в `deployment/reporting.yaml`. Геттеры: `GetAuthHealthAddress` в question и reporting, `GetQuestionHealthAddress` в reporting.
- Зависимость проверяется по живости, а не по готовности: отказ базы question не делает reporting неготовым (сценарий «Отказ зависимости не распространяется каскадом»). Живость — единственное, что зависимый сервис вправе требовать от соседа: чужая готовность — не его дело.
- Клиенты toolkit (`auth/client`, `question/client`) и адаптеры `auth_service`, `question_service` не меняются: проверка идёт мимо бизнес-клиента, отдельным зондом.

Альтернативы. (а) `Ready` у `authclient.AuthClient` через `Health/Check` — отвергнуто вместе с gRPC-проверкой (D6). (б) `Ready` у `questionclient.Client` и пересылающие `Ready` в адаптерах `auth_service`, `question_service` — отвергнуто: бизнес-клиент знает другой адрес (gRPC `:8091`, приватный HTTP `:8081`), ему пришлось бы хранить второй адрес ради проверки; зонд по адресу из конфига — одна функция на три места.

### D9: базовые образы — закреплённые теги

- `dockerfile`: `golang:1.27-alpine` → `golang:1.27.5-alpine`; четыре `FROM alpine:latest` (стадии `question`, `auth`, `notificationhub`, `reporting`) → `alpine:3.25.0`. `toolkit/nats/migrations/dockerfile`: те же два тега. В обоих dockerfile теги одинаковы.
- Значения — версии образов, вытянутых при проектировании: `alpine:latest` отдаёт `3.25.0`, `golang:1.27-alpine` — `go1.27.5`; версия Go совпадает с `go 1.27` в `go.mod`.
- `AGENTS.md`: порядок обновления — базовые образы закреплены конкретными версиями и обновляются периодически, как остальные зависимости: одной правкой в обоих dockerfile, `latest` не используется; после обновления `task services:build`, L1 и L2 зелёные.

Непривилегированный пользователь в образах — вне change (`study_platform-mp3`).

Альтернативы. (а) Digest вместо тега — отвергнуто: непрозрачное значение при том же эффекте; уровень закрепления как у `postgres:16` и `nats:2.11.7`. (б) Оставить плавающие теги — отвергнуто решением З4.

### D10: оркестрация — миграции, healthcheck, taskfile, CI

**Compose.**

- Сервис `postgres-migrate`: образ `migrate/migrate:v4.17.1` (entrypoint образа — `migrate`), `depends_on: postgres: service_healthy`, каталоги миграций монтируются read-only, `entrypoint` заменяется на `/bin/sh -c`, команда применяет наборы в порядке taskfile — question (`x-migrations-table=kvs_migrations`), затем auth (`x-migrations-table=auth_migrations`); хост в DSN — `postgres:5432`; `restart: "no"`; профили `services`, `l1`, `l2`.
- `question_app` и `auth_app` получают `depends_on: postgres-migrate: condition: service_completed_successfully` — по образцу уже существующей зависимости `question_app`, `notificationhub_app`, `reporting_app` от `nats-migrations`. reporting и notificationhub базу не используют и от мигратора не зависят.
- `auth_app` дополнительно получает `depends_on: nats: service_healthy`: сервис соединяется с NATS при старте и без этого перезапускается рестарт-политикой до готовности брокера.
- `healthcheck` четырёх приложений — одинаковая строка, адрес `127.0.0.1:8060` внутри контейнера (D6). Порт состояния публикуется на хост только на loopback: `127.0.0.1:8060:8060` (auth), `127.0.0.1:8061:8060` (question), `127.0.0.1:8062:8060` (reporting), `127.0.0.1:8063:8060` (notificationhub).

**Команды поднятия.** Форма зависит от профиля. В `services` и `l2` есть приложения, зависящие от обоих одноразовых сервисов (`nats-migrations` — три приложения, `postgres-migrate` — `auth_app`, `question_app`), поэтому один `up --wait` и держит порядок, и ждёт готовности. В `l1` приложений нет: там `up --wait` получает список инфраструктуры, а миграторы запускаются отдельными `run --rm` (правило Compose — в Context). Все строки проверены на реальном стенде с образами стенда, реальным NATS-мигратором, `migrate/migrate:v4.17.1` и каталогами миграций проекта (Compose v5.6.1).

| Профиль | Команда | Успех | Отказ |
|---|---|---|---|
| `l1` | `docker compose --profile l1 up -d --wait --wait-timeout 120 postgres nats jaeger` | 0 | 1: инфраструктура не стала здоровой за 120 с |
| `l1` | `docker compose --profile l1 run --rm nats-migrations` | 0 | код выхода мигратора; `run` сам ждёт `service_healthy` у `nats` |
| `l1` | `docker compose --profile l1 run --rm postgres-migrate` | 0: на свежей базе применены все версии, повторно — 0 `no change` | 1, в том числе при dirty-версии (`Dirty database`); `run` сам ждёт `service_healthy` у `postgres` |
| `services`, `l2` | `docker compose --profile <профиль> up -d --wait --wait-timeout 120` | 0: свежий стенд и повторный запуск; мигратор завершился до старта приложений — на свежем стенде и когда команда запускает остановленные приложения («Перезапуск зависимого приложения» ниже) | 1: мигратор завершился с ошибкой — `didn't complete successfully: exit 1`, мигратор `Exited (1)`, `auth_app` и `question_app` не запущены (на свежем стенде — `Created`); или приложение не стало healthy за `start_period + interval × retries` (никогда не готовое приложение — 1 за 47 с) |

Task останавливается на первой команде с ненулевым кодом, поэтому в `l1_test` тесты не запускаются на стенде с неприменёнными миграциями, а `services:run` не возвращает управление на неготовом стенде.

**Перезапуск зависимого приложения** — важно для проверки порядка старта. `docker compose start <приложение>`, как и `up`, запускающий остановленное приложение, перезапускает одноразовые сервисы, от которых оно зависит через `service_completed_successfully`, и удерживает старт приложения до их успешного завершения. Поэтому `State.FinishedAt` контейнера мигратора относится к последнему такому запуску, а не к подъёму стенда (проверено: `stop auth_app` → `start auth_app` даёт код 0, но мигратор завершается позже работающего `question_app`; `start question_app` перезапускает оба мигратора; повторный `up --wait` при работающих приложениях даёт код 0 и те же перевёрнутые отметки). Вывод для тестов: следы первого подъёма стенда по отметкам не читаются — проверка порядка сама приводит зависимые приложения в состояние «после одного запуска» (раздел «Швы для тестов», L2). Альтернатива — условие «тесты порядка объявлены в файле раньше тестов, останавливающих `auth_app` или `question_app`», — отвергнута: держится на договорённости и даёт красный тест при любом тесте с `stop`, добавленном выше.

**Отказная ветка миграций** (проверка в задаче 7.2, ручная). Форма «dirty → `down` без `-v` → `up --wait`» на этом compose невоспроизводима: у `postgres` нет именованного тома, `down` отдаёт новую пустую базу, мигратор применяет всё заново с кодом 0. Рабочая форма на профиле с приложениями (`services` или `l2`) без пересоздания контейнера `postgres`: `stop` зависимых приложений → пометить версию dirty (`update kvs_migrations set dirty = true` — таблица набора question; у auth своя, `auth_migrations`) → `up --wait` → код 1, мигратор `Exited (1)`, `auth_app` и `question_app` не запущены → снять dirty → `up --wait` → код 0.

**taskfile.**

- `services:run`, `services:restart`: `down -v` → (`services:build` в `run`) → `up -d --wait --wait-timeout 120`. Вызов `task postgres:migrate:up` убирается.
- `l1_test`: `down -v` → три команды профиля `l1` из таблицы по порядку → тесты → `down -v`.
- `l2_test`: `down -v` → `services:build` → `up -d --wait --wait-timeout 120` → тесты → `down -v`.
- Задачи `postgres:migrate:*` и `nats:migrate:up` остаются для запуска миграций на хосте без compose.
- Алиасы: `grpc:generate` → `aliases: [proto]`, `swag_gen` → `aliases: [swagger]` — имена, на которые ссылается `AGENTS.md:132`.

**CI.**

- Job `test-l2`: `docker compose --profile l2 down -v` → `up -d --wait --wait-timeout 120`; вызов `task postgres:migrate:up` убирается. Job `test-l1` не меняется: он вызывает `task l1_test` и получает исправные команды из taskfile.
- Шаг `Install migrate` в `setup-environment` удаляется: ни один job не вызывает мигратор на хосте. Правка CI — отдельный коммит.
- За шагом тестов — шаг `Stand state on failure` (`if: failure()`): `docker compose --profile l2 ps -a` и логи четырёх приложений (`--tail 60`). Без него причина падения `up --wait` недоступна: runner уничтожается вместе с контейнерами. Добавлен по ходу 7.4 — по этому шагу найден `study_platform-05i`.
- `setup-environment` пишет в `.env` ключ `EMAIL_PASSWORD` (значение — вход `mail-password`): `notificationhub` читает `os.Getenv("EMAIL_PASSWORD")` и завершает процесс при пустом пароле. Прежний ключ `MAIL_PASSWORD` до приложения не доходил, сервис падал на старте в каждом прогоне CI, но `up -d` без ожидания готовности этого не показывал. Охрана — `TestEnvFileProvidesVariablesAppsRead` в `test/ci/env_secret_test.go`: ключи `.env` сверяются с литеральными `os.Getenv` в исходниках сервисов. Исправление — в рамках 7.4 (`study_platform-05i`).

Альтернативы. (а) В `l1` один `up --wait` без списка сервисов — отвергнуто: код 1 в трёх прогонах из трёх (Context). (б) Оставить в `l1` один `up --wait`, снабдив миграторы зависимостью от инфраструктуры, — не помогает: ошибку ожидания вызывает сам факт завершения одноразового сервиса, на который никто не ссылается через `service_completed_successfully`, а в `l1` ссылаться некому. (в) Два сервиса миграций (question, auth) без оболочки — отвергнуто: вдвое больше yaml ради того же порядка. (г) `down` в compose-миграторе — не добавляется: откат остаётся задачей taskfile (`study_platform-87l` — про мигратор NATS). (д) `depends_on` приложений друг на друга (`question_app` → `auth_app`) — не добавляется: готовность question сама отражает доступность auth, а зависимость контейнеров усложнила бы перезапуски. (е) Проверять отказную ветку миграций автоматическим L2-тестом — отвергнуто: потребовал бы пересоздания стенда внутри прогона.

### D11: документация и ADR

| Файл | Что меняется | Задача |
|---|---|---|
| `AGENTS.md` | убирается «Known debt: `uuid` …» (строка 146); правило импортов дополняется изоляцией `port`/`adapter` (З3); строка про coverage (159) заменяется одним предложением без чисел: coverage не гейтируется и ниже 100%, измеряется `go test -cover ./...` (гейт и измеренное состояние — `harden-tests`); в Architecture — одна строка о порте состояния; рядом с правилом о новых зависимостях — порядок обновления базовых образов (D9) | 2.6, 6.1 |
| `readme.md` | Go 1.27 вместо 1.25 (строка 83); раздел «Тестирование»: L1 — контейнеры PostgreSQL и NATS, миграции применяют сервисы compose; «Быстрый старт»: стенд ждёт готовности, адреса порта состояния четырёх сервисов | 6.2 |
| `CLAUDE.md` | удаляются заглушки `_Add …_` (строки 65–81); файл остаётся указателем на `AGENTS.md` | 6.3 |
| `question/docs/DEVELOPMENT.md` | установка `golangci-lint` по пути v2 (строка 19: путь без `/v2` — ветка v1, она не читает конфиг `version: "2"`); установка `mockgen` (строка 25) | 1.4 |
| `question/docs/DEPLOYMENT.md` | раздел «Health Check» (строки 323–331): вместо `curl …/kvs/v1/topics` — `/health/live`, `/health/ready` порта состояния | 5.8 |
| `docs/adr/service-health.md` (новый, каталог создаётся этим файлом) | контекст, решение (D6–D8, healthcheck по готовности), последствия | 4.5 |

Числа coverage в `AGENTS.md` не появляются: файл правил, и его меняет уже этот change (`Ready` в адаптерах) и каждая следующая задача эпика. Измеренное состояние остаётся в bd.

ADR один — по порту состояния: это решение уровня системы, которому обязаны следовать новые сервисы. Правила depguard живут в `AGENTS.md` (дублировать их в ADR не нужно), замена библиотеки моков, миграции в compose и закрепление тегов образов — решения о зависимостях и среде разработки, фиксируются здесь.

Перекрёстные ссылки на соседние changes (правки в них — вне этого change):

- `unify-contracts/specs/auth-http-access/spec.md:85–92` «Health-эндпоинты без аутентификации» повторяет Liveness `service-health` (без аутентификации) — при планировании `study_platform-kkk.3` снимается как дубль.
- `readme.md:121` — пометка «(в разработке)» у CQRS для Reporting не снимается: ложность пометки не показана, раздел «Планы» целиком — `rewrite-docs`.

Полная замена остальных разделов документации — `rewrite-docs`.

## Трассировка

Сокращения: `SH` — `specs/service-health/spec.md`, `PR` — `proposal.md`, раздел What Changes. Пункты tooling спекой не покрываются — их трассировка идёт к брифу `study_platform-kkk.2` и `PR` (прецедент: `harden-tests`, `skip_specs`).

| Требование / сценарий | Решение | Задачи |
|---|---|---|
| SH «Порт проверок состояния»: «Бизнес-порт не отдаёт проверки состояния» | D6 (отдельный слушатель; бизнес-HTTP-порты не меняются) | 5.1, 5.2 |
| SH «Liveness»: «Процесс запущен», «Зависимость недоступна» | D6 | 4.1, 4.2, 5.1, 5.2, 5.4, 6.2 |
| SH «Readiness»: «Все проверки успешны», «Часть зависимостей недоступна», «Проверка не завершается в срок» | D6 (бюджет), D7 (сбор имён) | 4.1, 4.2 |
| SH «Readiness»: «База данных недоступна», «Брокер недоступна», «Зависимость восстановилась» | D7 (таблица проверок) | 4.1, 4.3, 4.4, 5.1, 5.2 |
| SH «Readiness»: «Сервис-зависимость не отвечает»; SH «Состав проверок готовности»: «Отказ зависимости не распространяется каскадом» | D8 (зонд живости) | 4.1, 4.2, 5.1, 5.2 |
| SH «Оркестрация использует готовность»: «Старт стенда», «Контейнер приложения unhealthy», «Приложение не становится готовым» | D10 (healthcheck, `--wait`) | 5.1, 5.4, 5.5, 7.1, 7.2 |
| SH «Миграции до старта приложений»: оба сценария | D10 (сервис `postgres-migrate`, `depends_on`, `run --rm`) | 5.1, 5.3, 5.5, 5.6, 7.2 |
| PR: depguard, границы слоёв | D1, D2 | 2.1–2.6 |
| PR: моки | D3 | 1.1–1.4 |
| PR: мёртвый код и ошибки | D4 | 3.1, 3.2, 3.5 |
| PR: переименования | D5 | 3.3–3.5 |
| PR: документация и taskfile | D10 (алиасы), D11 | 2.6, 4.5, 5.5, 5.8, 6.1–6.4 |
| PR: базовые образы | D9 | 5.7, 6.1 |

## Границы слоёв

Направление зависимостей не меняется: `entities` ← `cases` ← `ports` / `adapters`; wiring — в `pkg/application`. Порт состояния — инфраструктура toolkit: домен и cases его не знают.

| Пакет | Слой | Изменение | Импорты |
|---|---|---|---|
| `toolkit/pkg/port/health` (новый) | toolkit | `Check`, `Port`, `NewLiveProbe` | stdlib, `github.com/pkg/errors`; без chi и grpc |
| `toolkit/pkg/port/nats`, `toolkit/pkg/broker/nats/publisher` | toolkit | `Ready` | без новых |
| `auth/internal/adapter/storage/postgres`, `question/…/storage/postgres` | adapter | `Ready`; удаление мёртвого | как сегодня |
| `*/internal/adapter/config` (четыре сервиса) | adapter | геттеры `health.port`, `health.timeout`; адреса состояния зависимостей (question, reporting) | без новых |
| `auth/internal/adapter/introspector` | adapter | импорт интерфейса | `auth/internal/port` → `auth/internal/cases` |
| `auth/internal/port/http/public`, `auth/internal/port/grpc/private` | port | тип параметра `WithFactory` | `auth/internal/cases` вместо `auth/internal/port` |
| `auth/internal/cases` | cases | интерфейс `CommandFactory` | без новых |
| `question/internal/adapter/storage/postgres` | adapter | удаление пустого импорта | без `port/http/public` |
| `reporting/internal/entities` | entities | `ErrReportingServiceStopped` | без новых |
| `*/pkg/application` | wiring | порт состояния с проверками | `toolkit/pkg/port/health`, конкретные адаптеры |

Не меняются: `toolkit/pkg/port/http`, `toolkit/pkg/port/grpc`, `toolkit/pkg/httpx`, `toolkit/pkg/auth/client`, `toolkit/pkg/question/client`, адаптеры `auth_service` и `question_service` сервисов.

После D1 `adapter` больше не импортирует `port` ни в одном сервисе. Обобщения для двух и более сервисов (порт состояния, зонд живости, `Ready` портов) живут в `toolkit`; список проверок конкретного сервиса — только в его wiring.

## Доменная модель

Доменная модель не меняется: проверки состояния — свойство процесса и его соединений, а не предметной области. Касаются домена только удаления и переименования без изменения поведения:

- **question, `Session` (машина состояний)**: инвариант «сессия сохраняется только в состояниях `active` и `completed`» прежде выражался недостижимой веткой записи `init state`; теперь `StoreSession` возвращает `ErrInvalidState` для остальных состояний, и это фиксируется L1-тестом (раздел «Швы для тестов»). `InitSessionState` остаётся начальным состоянием сессии в памяти.
- **question, `UserAnswer`**: `ErrUnprocessibleEntity` → `ErrUnprocessableEntity`, смысл и текст сообщения неизменны, кроме орфографии.
- **reporting, `ReportingService`**: sentinel остановленного сервиса переезжает в `entities`; инвариант «операции после `Stop` возвращают ошибку» не меняется.
- Удаляемые константы (`DefaultTopicTimeLimit`, `HTTPFormat`, `TitlePrefix`, `SessionFinishedEventType`, `auth` `DefaultTopicLimit`) не участвовали ни в одном инварианте.

## Модель ошибок

Новые sentinel в `entities`: `reporting.ErrReportingServiceStopped` (перенос). Toolkit: `health.ErrInvalidParam`, `health.ErrDependencyUnavailable`, `natsport.ErrInternal` (новые); остальные проверки используют существующие sentinel своих пакетов.

| Слой | Ошибка | Источник | Транспорт |
|---|---|---|---|
| toolkit | `health.ErrInvalidParam` | `health.New`: пустой `Addr`, `Timeout <= 0`, проверка с пустым именем или `nil`-функцией | ошибка wiring на старте |
| toolkit | `health.ErrDependencyUnavailable` | зонд живости: код не 200 или запрос не прошёл | только факт ошибки → имя в `dependencies` |
| adapter (auth, question) | `entities.ErrInternal` | `postgres.Storage.Ready`: `Ping` не прошёл | то же |
| toolkit | `publisher.ErrInternal`, `natsport.ErrInternal` | `Ready`: соединение не установлено | то же |
| toolkit | — | `/health/ready` при непустом списке недоступных | 503 `{"status":"degraded","dependencies":[…]}` без текстов ошибок |
| question | `entities.ErrInvalidState` | `StoreSession` для состояния вне `active`/`completed` | как раньше для ошибок хранилища |

- Все обёртки — `github.com/pkg/errors` с сохранением цепочки. Тексты ошибок проверок наружу не отдаются и не логируются: ответ называет только зависимость.
- Тела ответов порта состояния — не единый HTTP-envelope (`{"status_code",…,"err_msg"}`): они описаны спекой `service-health` и при введении единого envelope (`unify-contracts`) остаются вне его.

## Швы для тестов

Существующие сигнатуры не меняются, если не указано иное. Скелет с `panic("not implemented")` нужен для новых сигнатур: `health.New`, `(*health.Port).handler`, `health.NewLiveProbe`, `Ready` у `publisher.Publisher`, `natsport.Port`, обоих `postgres.Storage`. Поля соединения для швов — не скелеты, а эквивалентная замена существующего кода; их вносит разработчик в задаче 4.2 (критика, раунд 3): `publisher.Publisher` — новое поле `nc *nats.Conn`; `natsport.Port` — поле `nc` типа `atomic.Pointer[nats.Conn]` с доступами `Store`/`Load` на месте прежних обращений в `Start` и `Stop` (D7). В 4.3 тестировщик добавляет только скелеты `Ready`. Остаточные скелеты ловит гейт оркестратора (`grep`).

**Изолированные (toolkit, без инфраструктуры)**

| Сценарий | Шов | Наблюдаемое |
|---|---|---|
| SH «Liveness»: «Процесс запущен»; SH «Readiness»: «Все проверки успешны» | `package health`; `New(Config{Addr: "127.0.0.1:0", Timeout: …}, Check{Name: "postgres", Check: ok})`; `p.handler()`; `httptest.NewRequest` + `httptest.NewRecorder` | `/health/live` и `/health/ready` — 200, тело `{"status":"ok"}`, `Content-Type: application/json`; запрос без `Authorization` |
| SH «Liveness»: «Зависимость недоступна» (уровень порта) | `New(cfg, Check{Name: "postgres", Check: failing})` | `/health/live` — 200: liveness проверки не запускает |
| SH «Readiness»: «База данных недоступна» и др. — под любым именем | `New(cfg, Check{Name: "postgres", Check: failing}, Check{Name: "nats", Check: ok})` | 503, тело `{"status":"degraded","dependencies":["postgres"]}` |
| SH «Readiness»: «Часть зависимостей недоступна» | три проверки, две падают | `dependencies` перечисляет ровно две, в порядке объявления |
| SH «Readiness»: «Проверка не завершается в срок» | `Timeout: 200ms`; проверка ждёт `<-ctx.Done()` и возвращает `ctx.Err()` | 503 с именем зависимости, ответ получен раньше 200 мс |
| Иной метод, иной путь | `POST /health/live`; `GET /other` | 405; 404 |
| Зонд живости (D8) | `NewLiveProbe(<адрес>)`, где адрес — `httptest.Server.URL` без схемы `http://`, то есть `host:port`, как адрес из конфигурации; сервер закрыт | 200 — `nil`; 503 и закрытый сервер — ошибка, `errors.Is` до `health.ErrDependencyUnavailable` |
| Ошибки конфигурации | `New` с пустым `Addr`, с `Timeout <= 0`, с проверкой с пустым именем, с `nil`-функцией | `errors.Is` до `health.ErrInvalidParam` |

**L1 (`KVS_TEST_L1`, стенд: `TEST_PG_CONN`, `TEST_NATS_CONN`)** — файлы с тегом `KVS_TEST_L1`.

| Сценарий | Шов | Наблюдаемое |
|---|---|---|
| SH «Readiness»: `postgres` | auth и question: `makeDB(t)`; `Ready(ctx)`; затем `Close()` и снова `Ready` | `nil`; после закрытия пула — ошибка |
| SH «Readiness»: `nats` (публикатор) | `package publisher`; `NewPublisher(natsUrl)`; изнутри пакета: `Publisher` с живым `*nats.Conn` и с соединением, закрытым через `nc.Close()` | `nil`; закрытое соединение — ошибка |
| SH «Readiness»: `nats` (порт потребителя) | `package nats` (`toolkit/pkg/port/nats`): `NewPort(cfg, WithHandler(…))` без `Start` — инфраструктура не нужна; затем то же поле `p.nc.Store(nc)` с живым и закрытым соединением | до `Start` — ошибка; живое соединение — `nil`; закрытое — ошибка |
| Инвариант `StoreSession` (D4) | `package postgres` (question): `StoreSession` для сессии в `InitState` | `errors.Is` до `entities.ErrInvalidState`; красный до удаления ветки, зелёный после |

**L2 (`KVS_TEST_L2`, `test/l2/health_l2_test.go`)** — выполняются на хосте стенда, docker доступен. Адреса портов состояния: auth `http://localhost:8060`, question `http://localhost:8061`, reporting `http://localhost:8062`, notificationhub `http://localhost:8063`. Управление зависимостью — `docker compose --profile l2 stop|start <сервис>` с рабочим каталогом — корнем репозитория (иначе compose возьмёт другое имя проекта); восстановление — в `t.Cleanup`. Идентификаторы контейнеров для `docker inspect` — `docker compose --profile l2 ps -q <сервис>`, а не имена: у приложений нет `container_name`. Учётные данные не нужны.

Условия, без которых таблица ненадёжна:

- **Без `t.Parallel()`, включая подтесты.** В `test/l2` 18 из 22 тестов верхнего уровня параллельны (Context). Останавливающие контейнеры тесты безопасны, только пока последовательны: Go доигрывает последовательные тесты верхнего уровня до конца, прежде чем продолжить приостановленные параллельные; `t.Parallel()` в health-тесте — преобладающий стиль каталога — остановил бы контейнеры под идущими параллельными тестами. Параллельность существующих тестов не снимается. Проверка условия — в задаче 5.1: `grep -c 't.Parallel()' test/l2/health_l2_test.go` — 0.
- **Независимость от порядка тестов в файле.** Тесты, восстанавливающие `auth_app` и `question_app` через `start`, перезапускают миграторы, от которых те зависят, и переворачивают отметки времени контейнера мигратора (D10, «Перезапуск зависимого приложения»). Поэтому ни один тест не читает следы первого подъёма стенда: проверка порядка старта сама останавливает оба зависимых приложения и запускает их одним `up --wait`, а тест «Старт стенда» ждёт `healthy` поллингом — после восстановления контейнер проходит `starting`. Условий на порядок объявлений в файле нет: позиция теста, остановившего `auth_app` или `question_app`, на остальные тесты не влияет.

| Сценарий | Действие | Наблюдаемое |
|---|---|---|
| SH «Порт проверок состояния»: «Бизнес-порт не отдаёт проверки состояния» | `GET /health/live` и `GET /health/ready` без авторизации на бизнес-HTTP-портах: auth `:8090`, question `:8080` и `:8081`, reporting `:8070` | `:8090`, `:8080`, `:8070` — 401 (introspection-middleware отвечает раньше маршрута); `:8081` — 404. Тело ни одного ответа — не `{"status":"ok"}` и не `{"status":"degraded",…}` |
| SH «Liveness»: «Процесс запущен»; SH «Readiness»: «Все проверки успешны» | без подготовки | четыре адреса: 200 и тела по спеке |
| SH «Readiness»: «База данных недоступна», «Зависимость восстановилась»; SH «Состав проверок готовности»: «Отказ зависимости не распространяется каскадом» | `stop postgres` | auth, question — 503 с `postgres`; reporting, notificationhub — 200: у question `/health/live` при этом 200. После `start postgres` — 200 везде |
| SH «Readiness»: «Брокер недоступна»; SH «Liveness»: «Зависимость недоступна» | `stop nats` | все четыре сервиса: `/health/ready` — 503 с `nats`, `/health/live` — 200 |
| SH «Readiness»: «Сервис-зависимость не отвечает» | `stop auth_app`; отдельно `stop question_app` | question, reporting — 503 с `auth`; reporting — 503 с `question` |
| SH «Оркестрация»: «Контейнер приложения unhealthy» | в том же тесте с `stop nats`: `docker inspect --format '{{.State.Health.Status}}'` контейнера `auth_app` | `unhealthy` за ограниченное время (не более 60 с), контейнер запущен |
| SH «Оркестрация»: «Старт стенда» | без подготовки; `docker inspect` контейнеров, `healthy` — поллингом до 60 с | четыре приложения `healthy`; `State.ExitCode == 0` у `postgres-migrate` |
| SH «Миграции до старта приложений»: «Миграции применены до старта приложений» | `docker compose --profile l2 stop auth_app question_app` → `docker compose --profile l2 up -d --wait --wait-timeout 120`; затем `docker inspect` | код 0; `State.ExitCode == 0` у `postgres-migrate`; его `State.FinishedAt` не позже `State.StartedAt` каждого из `auth_app` и `question_app`; отметки сравниваются после `time.Parse(time.RFC3339Nano, …)`, не как строки — `docker inspect` отдаёт время без завершающих нулей, и `…:38Z` лексикографически больше `…:38.10Z`, хотя по времени раньше. Стенд остаётся поднятым — отдельное восстановление не нужно |

- Ожидание состояний — поллинг с дедлайном (30 с на деградацию, 60 с на восстановление), без фиксированных `sleep`.
- Восстановление по сервисной зависимости ждёт только ответа `/health/live` зависимости: зонд делает один HTTP-запрос на пробу, без backoff переподключения.
- Форма проверки порядка — `stop` обоих зависимых приложений, затем один `up --wait` — выведена из проверенных фактов D10 (рабочая форма отказной ветки даёт код 0 при остановленных приложениях; `start` зависимого приложения перезапускает мигратор и держит порядок) и прогнана на игрушечном стенде с той же формой compose (критика, раунд 3: код 0, мигратор завершился раньше старта обоих приложений, 3 из 3). На реальном стенде выполняется впервые в задаче 7.1: фактический результат записывается в bd.
- Красные до правок: проверки портов состояния — до wiring (5.2), порты не слушаются; «Миграции применены до старта приложений» — до сервиса `postgres-migrate` в compose (5.3); «Старт стенда» — до `healthcheck` (5.4). Тест «Бизнес-порт не отдаёт проверки состояния» зелёный и до, и после wiring — защита от регрессии.
- `nats.event_timeout` и остальные удаления D4 тестов не имеют: удаляется то, чего ни один тест не достигает. `TestStorage_GetSession` (L1, question) тестировщик правит в 3.1: убирает запись и чтение сессии в состоянии `init state` (строки 87–92); после правки тест зелёный и до, и после удаления ветки. Новое поведение `StoreSession` фиксирует отдельный тест (таблица L1).
- Отказные сценарии оркестрации — «Миграции завершились ошибкой», «Приложение не становится готовым» — автоматическим тестом не покрываются: потребовали бы пересоздания стенда внутри прогона. Проверяются командами в задаче 7.2 с записью результата в bd.

**Tooling** (depguard, моки, мигратор, taskfile, CI, базовые образы) — юнит-тестов нет: проверяется командами в задачах групп 1, 2, 5 и 7.

## Паттерны

Новых паттернов нет — одобрение владельца не требуется.

| Паттерн | Применение |
|---|---|
| command, factory | auth: `CommandFactory` меняет пакет и видимость структуры, роль прежняя |
| options | не вводится в порт состояния: `health.New` получает конфигурацию и проверки явными параметрами |
| chain of responsibility | нотификаторы notificationhub — не затрагивается |

Порт состояния подключается через существующий интерфейс `port.BasePort` — новых абстракций для этого не нужно.

ADR — `docs/adr/service-health.md` (D11).

## Risks / Trade-offs

- **Имена зависимостей видны без аутентификации** → порт состояния отвечает без токена, но на хост публикуется только loopback (`127.0.0.1:8060–8063`); имена родовые (`postgres`, `nats`, `auth`, `question`), без адресов и текстов ошибок.
- **`up --wait` ждёт готовности, а не запуска** → при неготовности команда стенда падает по таймауту (`--wait-timeout 120`) или после `start_period` и попыток healthcheck, вместо старта «наполовину»; это цель change, а не побочный эффект. `start_period` обязателен: без него приложение объявляется unhealthy до того, как успеет соединиться (проверено).
- **Одноразовые сервисы под `up --wait`** → в профиле без приложений один `up --wait` с миграторами даёт код 1 при здоровой инфраструктуре (проверено); форма команд по профилям и коды выхода — D10, каждая строка проверена на реальном стенде.
- **Отказная ветка миграций невоспроизводима через `down`** → у `postgres` нет именованного тома, `down` отдаёт пустую базу; проверка идёт через `stop` приложений без пересоздания `postgres` (D10, задача 7.2).
- **`auth_app` без `depends_on: nats`** перезапускался рестарт-политикой до готовности брокера → зависимость добавлена (D10).
- **L2-тесты останавливают и поднимают контейнеры стенда** → health-тесты последовательны, условие «без `t.Parallel()`» записано и проверяется в 5.1 и 7.3; остальные 18 тестов остаются параллельными; восстановление в `t.Cleanup`, дедлайны вместо `sleep`; удлиняют job L2, по оценке, на полторы-две минуты (остановки и восстановления зависимостей плюс один `up --wait` в проверке порядка). Флак по правилу владельца разбирается, а не изолируется.
- **Отметки времени мигратора переживают перезапуски зависимых приложений** → проверка порядка старта не зависит от порядка тестов: она сама приводит зависимые приложения в состояние «после одного запуска» (D10, «Перезапуск зависимого приложения»). Форма `stop` обоих приложений → один `up --wait` выведена из проверенных фактов и прогнана на игрушечном стенде, на реальном — впервые в задаче 7.1; при ином результате правится форма теста, а не сценарий.
- **Compose-мигратор дублирует задачи taskfile** → осознанно: compose — для стенда и CI, taskfile — для хоста без compose.
- **Новый внешний образ в compose** → версия закреплена (`v4.17.1`, совпадает с сегодняшней установкой в CI); одобрено (О2).
- **Базовые образы закреплены срезом на сегодня** → обновляются периодически одной правкой в обоих dockerfile, порядок — в `AGENTS.md` (D9).
- **Depguard закрепляет правила срезом на сегодня** → change, расширяющий правила импортов (например, `toolkit/pkg/accessor` для cases в `complete-authorization`), обязан править `.golangci.yml` и `AGENTS.md` одной правкой.
- **Ключ `nats.event_timeout` удаляется и возвращается** → `question-session-domain` вернёт его для outbox; удаление сейчас убирает мёртвый ключ из четырёх конфигов.
- **`StoreSession` возвращает ошибку для `init state`** → в production недостижимо (`SetQuestions` до сохранения); чтение старых строк остаётся; поведение зафиксировано L1-тестом.
- **Замена моков затрагивает 23 тестовых файла, переименование `CovertToFormat` — ещё три теста reporting** → правки тестов выполняет тестировщик до реализации; правки под D4 и под D5 разведены по разным задачам (3.1, 3.3), поэтому на границе каждой задачи гейты зелёные.
- **Числа coverage не попадают в `AGENTS.md`** → файл утверждает только правило и команду измерения; измеренное состояние живёт в bd и не устаревает следующей задачей.

## Migration Plan

Миграций данных и смен контрактов нет. Откат — revert. Для разработчика меняется старт стенда: `task services:run` ждёт готовности (до двух минут), `migrate` на хосте больше не требуется для стенда, `mockgen` и `golangci-lint` ставятся командами из `question/docs/DEVELOPMENT.md`. Проверки состояния каждого сервиса — на порту `8060` внутри контейнера и на `127.0.0.1:8060–8063` хоста (D6).

## Open Questions

Нет.
