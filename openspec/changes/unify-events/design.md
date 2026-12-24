# Design: unify-events

## Context

Мотивация — в `proposal.md` (Why). Здесь только состояние, которое определяет решения части 3. Утверждения сверены с кодом на `5f5b907` (`main` после частей 1 и 2). Пути относительны к корню репозитория. Исходный дизайн на все четыре части — `openspec/changes/unify-contracts/design.md` на ветке `user/nvmaslenko/kkk.3`; номера его решений сохранены (D5, D9), чтобы сверять формулировки.

**События.** Живой контракт один — `toolkit/pkg/broker/nats/dto.go:5-47`: конверт `EventDTO{event_type, payload}` без версии (`:6-9`); отчётные события несут `payload []byte` (в JSON — base64) и ключ `recipient.Name` с заглавной буквы (`:25,31`). Полезная нагрузка результата ключируется текстом вопроса (`question/internal/entities/completed_session_state.go:84-93`, `reporting/internal/entities/session_result.go:20-21`), рендер итерирует map (`reporting/internal/adapter/representer/session_result_to_html_strategy.go:71-79`). Ещё четыре файла мертвы: `question/pkg/dto/broker_message.go`, `reporting/pkg/dto/session_result_dto.go`, `reporting/pkg/dto/report_event_dto.go` (одна строка `package dto`), `notificationhub/pkg/dto/event_dto.go` (пакет никто не импортирует). Субъект отчёта по сессии — `report.session_result_<ФИО студента>` (`session_result.go:90-101`); тем же значением hub проверяет тип (`notificationhub/internal/entities/normal_event.go:26-28`), ставит тему письма и префикс имени вложения (`notificationhub/internal/adapter/notifier/mail/base/notifier.go:144,163`, `.../telegram/notifier.go:72`). Стрим `report.>` покрывает субъект целиком (`toolkit/nats/migrations/cmd/main.go:156-165`), `MaxDeliver = -1` у потребителя (`:150,176`).

Старые потребители на незнакомый формат отвечают по-разному: consumer reporting подтверждает событие с незнакомым `event_type` молча — ветка `default` (`reporting/internal/port/nats/consumer.go:50-51,82-86`); consumer hub читает `payload` как `[]byte` (`dto.go:25`) и на объект в этом поле падает при разборе (`notificationhub/internal/port/nats/consumer.go:44-50`). Событие о динамической регистрации: субъект `report.short_password`, формат `text`, полезная нагрузка — четырёхзначный код (`auth/internal/cases/command/dynamic_registration_command.go:96,104`, `auth/internal/adapter/message_broker/nats/publisher.go:37-42`); журнал издателя с части 1 пишет только `kind` (`publisher.go:44`).

**Outbox.** Конверт собирается при завершении сессии и хранится в `kvs.outbox.payload` целиком (`question/internal/adapter/storage/postgres/storage.go:894-938`). Метка в `kvs.outbox.type` — `SessionResultEvent` (`:933`, `question/internal/entities/event/session_complete_event.go:9`); чтение падает целиком на неизвестной метке (`storage.go:988-993`), flush удаляет только опубликованные строки (`:1071-1073`). Неопубликованные строки публикует опросчик (`publishEvents`, `question/pkg/application/application.go:269-296`).

**Очередь задач reporting.** Consumer подтверждает сообщение в момент постановки задачи (`reporting/internal/port/nats/consumer.go:64-81`), а задача затем зовёт auth по gRPC (`reporting/internal/cases/reporting_service.go:234,248`): `nats consumer info` показывает подтверждения, а не выполнение. `Stop()` не дожидается очереди — `Worker` выбирает между задачей и `stopChan` (`:120-131`), подтверждённые, но невыполненные задачи теряются (`study_platform-50a.6`, P1). Consumer стартует вместе с HTTP-портом (`reporting/pkg/application/application.go:58-70`), compose не задаёт зависимость reporting от auth (`docker-compose.yml:190-194`) — событие, взятое до готовности auth, теряется так же (`study_platform-50a.7`, P1). Таймаут задачи — `reporting.async_timeout` (`reporting/internal/adapter/config/config.go:133-134`); успешная публикация оставляет запись `Message published successfully` (`toolkit/pkg/broker/nats/publisher/pub.go:77`). Истечение сессии считается по часам (`question/internal/entities/active_session_state.go:59`).

**Результат сессии.** Вопросы в `CompletedSessionState` держатся в map (`completed_session_state.go:20`), `GetQuestions()` итерирует map (`:117-124`); из БД вопросы грузятся `ORDER BY q.question_id`, идентификаторы — `BIGINT` (`storage.go:511-513`). Истёкшая сессия даёт результат без вопросов и ответов, не проверяя ответы (`:57-62`); reporting его отклоняет (`session_result.go:53-59`), а сообщение к этому моменту уже подтверждено (`consumer.go:79-81`) — отчёт теряется, в журнале остаётся ошибка задачи. То же при завершении без единого ответа. Шаблон отчёта уже предусматривает отсутствие ответа («Ответ не дан», `session_result_to_html_strategy.go:463-468`).

**Уже влитые регрессионные тесты части 1**, которых касаются задачи этой части. `TestGetAllCompletedUserSessions_DanglingAnswer` (`question/internal/port/http/public/completed_sessions_test.go:87`): истёкшая сессия с ответом на вопрос вне сессии — `GET /completed_sessions` отвечает 200, ответ пропускается с предупреждением (`buildAnswersList`, `question/internal/port/http/public/server.go:480-503`), результат сессии не отклоняется. `TestSendEvent_NoRegistrationSecretsInLog` (L1, `auth/internal/adapter/message_broker/nats/publisher_test.go:32`): в журнале издателя auth нет кода регистрации и контактов; сообщение он разбирает старым DTO (`:96-103`) и потому переписывается на контракт вместе с издателем.

**Правила импортов и стенд.** Depguard (`.golangci.yml:34-84`): `entities` (`:36-45`) и `cases` (`:46-60`) не импортируют toolkit (исключение для `cases` — `toolkit/pkg/tracer`); для `toolkit/**` правил нет; `port` и `adapter` импортируют toolkit. Видимость Go не позволяет `toolkit/` импортировать `*/internal/entities`. В этой части правила не меняются. В профиле `l2` notificationhub живой, секреты реальные (`docker-compose.yml:159-174`): каждое завершение сессии студента с ментором — реальная отправка. L2-сценарии проверяют только HTTP-ответы, доставку отчёта — нет (`test/l2/question_l2_test.go`); `TestCompleteSessionWithExpiredTime` пропущен (`:1246-1248`).

## Goals / Non-Goals

**Goals:**

- Один версионированный контракт событий; полезная нагрузка результата идентифицируется `question_id`, порядок списков определён.
- Отчёты по истёкшим сессиям и по сессиям без единого ответа доставляются; публичный результат сессии в HTTP прежний.

**Non-Goals** (закреплено за другими частями и changes):

- Часть 1 — ответы об ошибках HTTP и имена полей: сделана (`unify-http-errors`). Часть 2 — обмен с auth по gRPC: сделана (`unify-auth-grpc`). Часть 4 — проверка расхождения генератов в CI, правка `AGENTS.md`, удаление устаревших копий swagger.
- Хранение результата сессии (колонки `status`, `score`, порог `pass_score`), восстановление сессий, состояние outbox — `question-session-domain` (kkk.5). Здесь `Status`, `Score` и списки вводятся в домене и событии; хранение не меняется (`is_passed`, `comment`). Полезная нагрузка kkk.5 — `events/v1.SessionCompleted`.
- Нормализация ключей контактов, MIME-тип вложения, тема письма (`title`), подтверждения потребителей в toolkit, режим `sink` стенда — `reporting-notification-resilience` (kkk.6).
- Поведение динамической регистрации (kkk.10): `DynamicRegistrationStarted` описывает то, что уже передаётся.
- Обратная совместимость сообщений; полная актуализация документации (`rewrite-docs`) — обновляются только утверждения, которые change делает ложными (D9). Диаграммы hub (`docs/notificationhub/docs.md:170-178`, `notificationhub/docs/notification_hub_docs.md:7-17`) описывают классы, которых в коде нет уже сейчас, — не меняются. Дефекты и замечания вне спеки change — эпик багов `study_platform-50a`, отдельными PR.

## Решения владельца, действующие в части

| № | Вопрос | Решение | Где в дизайне |
|---|---|---|---|
| — | Словарь ошибок (2026-12-23) | Слои `entities` и `cases` ничего не импортируют из toolkit; исключение из правила импортов снимается (`SPLIT-PLAN.md:52`). Для части: конверт живёт в toolkit, им пользуются адаптеры и порты, домен — своими типами. | D5 (1, 4, 7–8), «Слои, домен и ошибки» |
| З3 | Форма результата сессии в HTTP | **А** — публичный ответ прежний: `is_success` и `grade` вычисляются из `Status`/`Score`, строки те же. Альтернатива: **Б** — HTTP тоже переходит на `status`/`score`. | D5 (4); `QHA` «Форма результата сессии в HTTP» |
| З5 | Граница с kkk.6 | **А** — только контракт: `contacts` передаётся как хранится, `content` строкой, имя вложения `<kind>.html`; нормализацию ключей, MIME-тип и тему письма делает kkk.6 (`reporting-notification-resilience`). Альтернатива: **Б** — нормализовать ключи здесь. | Non-Goals, D5 (8), Risks / Trade-offs |
| З8 | Порядок вопросов и два новых случая доставки | Порядок — **А**: по возрастанию числового `question_id`. Альтернативы: **Б** — в порядке ответов пользователя; **В** — в порядке показа при старте (правка хранения, kkk.5). Доставка — отчёты по истёкшей сессии и по сессии без единого ответа нужны. | D5 (3, 7) |
| — | `occurred_at` (2026-12-23) | Поле не добавляется: потребителя нет. Появится — добавляется аддитивно, без смены версии. | D5 (1, 5), альтернатива (л) |

З3, З5 и З8 подтверждены владельцем 2026-12-23 (ответ «по всем рекомендациям»). Отличия от исходного D5: из конверта, проверок `Unmarshal` и аргументов продюсеров убраны `occurred_at`; строки Context — по коду после частей 1–2; уточнён инвариант для истёкшей сессии (пункт 4) по уже влитому тесту части 1; depguard не меняется — словарь `toolkit/pkg/apperr` не вводится.

**Утверждение спеки (гейт владельца):** ______

## Decisions

### D5: События — версионированный контракт в `toolkit/pkg/events/v1`

**1. Пакет и конверт.** Новый пакет `toolkit/pkg/events/v1`: stdlib и `github.com/pkg/errors`, без NATS-клиента. Типы событий, конверт и функции кодирования — единственное место, где описан межсервисный контракт; сервисы хранят доменные типы, преобразование домен ↔ контракт — в адаптерах и портах.

```go
const Version = "1"

type Envelope struct {
	EventType string          `json:"event_type"`
	Version   string          `json:"version"`
	Payload   json.RawMessage `json:"payload"`
}

func NewEnvelope(eventType string, payload any) (Envelope, error)
func Marshal(env Envelope) ([]byte, error)
func Unmarshal(data []byte) (Envelope, error)
func (env Envelope) SessionCompleted() (*SessionCompleted, error)
func (env Envelope) ReportReady() (*ReportReady, error)
func (env Envelope) DynamicRegistrationStarted() (*DynamicRegistrationStarted, error)
```

- `NewEnvelope` проставляет `Version` и кодирует полезную нагрузку: версия в одном месте, производитель задаёт только тип. `Marshal` отдаёт байты сообщения; `Unmarshal` читает конверт; типизированные методы проверяют `event_type` и декодируют полезную нагрузку в тип.
- Проверки в пакете — только структурные, по контракту. Ошибки пакета: `ErrMalformed` (не JSON; отсутствует обязательное поле конверта — `event_type`, `payload`; полезная нагрузка не декодируется в тип; значение вне перечисления), `ErrUnsupportedVersion` (`version != "1"`, включая отсутствующее поле — пустую строку), `ErrEventTypeMismatch` (тип не соответствует методу). Порядок в `Unmarshal` фиксирован: разбор JSON → версия → обязательные поля. Версия проверяется раньше обязательных полей и в набор `ErrMalformed` не входит: строка старого формата без `version` получает `ErrUnsupportedVersion` (подтверждение с предупреждением у потребителя), а не `ErrMalformed`. Ошибки пакета не несут тело сообщения и его фрагменты — только причину (имя поля, значение версии, несоответствие типа): в теле отчёта с ФИО и код регистрации. Бизнес-правила (ответ ссылается на вопрос сессии, порог сдачи) остаются в доменах сервисов. Потребители и издатели журналируют субъект, `event_type`, `kind` и причину ошибки — не тело, не полезную нагрузку и не `content` (сегодня так делает издатель auth — `publisher.go:44`; consumer reporting пишет только субъект — `consumer.go:34`).

**2. Типы полезной нагрузки.**

| Тип | Поля JSON | Субъект |
|---|---|---|
| `SessionCompleted` | `user_id`, `topics`, `questions[]{question_id, subject}`, `answers[]{question_id, selections}`, `status`, `score` | `sessions.result` |
| `ReportReady` | `kind` (`session_result` \| `passed_topics`), `format` (`html`), `content` (UTF-8 строка), `recipient{id, contacts}` | `report.<kind>` |
| `DynamicRegistrationStarted` | `content` (UTF-8 строка), `recipient{id, contacts}` | `report.short_password` |

Константы `event_type` и субъектов живут в том же пакете; имя события в конверте — `SessionCompleted`, `ReportReady`, `DynamicRegistrationStarted`. `question_id` — строка, как в HTTP DTO question и в домене (`Question.ID() string`, `UserAnswer.questionID string`). Варианты вопроса в событие не входят: отчёт их не выводит (`session_result_to_html_strategy.go:71-79,452-470`), потребителя у поля нет. По проводам меняется против сегодняшнего DTO (`dto.go:22-42`): `payload []byte` (base64) → `content`-строка; ключ `recipient.Name` исчезает (`id`, `contacts`); появляется `version`.

**3. Смысл полей `SessionCompleted`.** `questions` — все вопросы сессии; `answers` — как отправил пользователь, часть вопросов может остаться без ответа. `status`: `expired`, иначе `passed` при `score ≥ 60`, иначе `failed`. `score` — доля верных ответов × 100 без округления; знаменатель — число вопросов сессии, как сегодня (`completed_session_state.go:81`); для `expired` — 0. Порядок списков: оба сортируются по возрастанию числового `question_id` — совпадает с порядком загрузки из БД (`storage.go:512-513`); идентификатор, не разбирающийся как число (только в тестах; в БД — `BIGINT`), считается нулём.

**4. Домен question.** `entities.SessionResult` теряет `IsSuccess`, `IsExpire`, `Grade` (`question/internal/entities/session.go:82-90`) и получает `Status` (перечисление `passed | failed | expired`), `Score float64` и списки `Questions{QuestionID, Subject}`, `Answers{QuestionID, Selections}`.

- Инварианты: `expired` влечёт `Score = 0`; иначе `passed` тогда и только тогда, когда `Score ≥ DefaultBorderResult` (`completed_session_state.go:16`); `Questions` содержит все вопросы сессии; списки заполняются и для истёкшей сессии (сегодня пустые — `:57-62`).
- Ответ с `question_id` вне вопросов сессии: для неистёкшей сессии — `ErrInvalidParam` (как сегодня, `:70-75`); для истёкшей — не ошибка и в `Answers` не попадает: результат истёкшей сессии и сегодня не проверяет ответы (`:57-62`), это охраняет `TestGetAllCompletedUserSessions_DanglingAnswer` (Context).
- Хранение не меняется: запись `StoreSession` заполняет прежние колонки из нового результата — `is_passed = (status == passed)`, `comment` — прежняя строка (`storage.go:286-287`; колонку `comment` никто не читает — `:720,:725-726`). Текст для `comment` и для HTTP-поля `grade` считает один метод домена — `(*SessionResult).GradeText() string`, в сегодняшнем формате (`"%.2f percents"`, `"session expired"` — `completed_session_state.go:60,82`); его используют адаптер хранилища и HTTP-порт. Колонки `status`/`score` и порог из конфига — kkk.5.

Форма результата в HTTP. Обе HTTP-точки берут результат из домена (`server.go:324-326`, `:466-468`); восстановление завершённой сессии пересобирает состояние из вопросов и ответов (`storage.go:775-776`). Публичный ответ прежний — `is_success = (status == passed)`, `grade` — `GradeText()`; `buildAnswersList` (`server.go:480-503`) не меняется. Для фронта ничего не меняется — требование `QHA` «Форма результата сессии в HTTP».

**5. Outbox.** Конверт собирает адаптер хранилища при завершении сессии (`storage.go:894-938`): `NewEnvelope(SessionCompletedEventType, payload)` → `Marshal` → `kvs.outbox.payload`. Строка outbox остаётся готовым сообщением. Метка в `kvs.outbox.type` не меняется — `SessionResultEvent`: переименование метки вместе с `event_type` заблокировало бы публикацию всех строк после релиза, если бы в outbox осталась старая (Context). Метка внутренняя, с типом события в конверте она не связана. Строки, записанные до релиза, не имеют `version` → у потребителя `ErrUnsupportedVersion` → подтверждение и предупреждение (сценарий «Строка outbox без версии»); их отчёты теряются, условие выкладки — «Выкладка».

**6. Субъект отчёта по сессии** — `report.session_result` вместо `report.session_result_<ФИО студента>`: субъект не содержит персональных данных, hub различает отчёты полем `kind`, а не суффиксом субъекта. Стрим `report.>` и фильтр потребителя покрывают оба субъекта (`main.go:156-165`) — миграции стримов нет.

**7. reporting.** Consumer декодирует конверт методом `SessionCompleted()` и строит `entities.SessionResult` со списками `Questions{QuestionID, Subject}`, `Answers{QuestionID, Selections}`. Валидация ослабляется: `answers` может быть пустым, `questions` — нет (сегодня пустые карты отклоняются — `session_result.go:53-59`); `status` вне перечисления — `ErrInvalidParam`. Ошибка контракта (`ErrUnsupportedVersion` — предупреждение, `ErrMalformed` и `ErrEventTypeMismatch` — ошибка) → подтверждение без повторной доставки; в журнал уходят субъект и причина, не тело (D5, пункт 1). HTML строится по списку `Questions` в порядке события, ответ ищется по `question_id`; отсутствует — «Ответ не дан» (шаблон уже умеет); статус («Успех», «Неудача», «Время истекло»), цвет и строка резюме выводятся из `Status`/`Score` (`session_result_to_html_strategy.go:81-99`) — резюме та же пара строк, что `GradeText()` question, её считает HTML-стратегия. Publisher кодирует `ReportReady` (`kind`, `format: html`, `content` — готовый HTML, `recipient`) и публикует на `report.<kind>`; журнал издателя — только `kind`, как сегодня (`reporting/internal/adapter/message_broker/nats/publisher.go:35`).

Доменный `Kind()` остаётся `report.<kind>`. `SetMessageType()` у `SessionResult` ставит `report.session_result` (`ReportType` + `SessionResultType`; сегодня — с суффиксом ФИО, `session_result.go:90-96`), у `PassedTopicsReport` — `report.passed_topics`, как сегодня (`passed_topics_report.go:90-92`); в cases он вызывается перед `ConvertToFormat` (`reporting/internal/cases/reporting_service.go:300-302`). Стратегии HTML выбираются по подстрокам `Kind()` — `report` и `session_result` / `passed_topics` (`session_result_to_html_strategy.go:19-25`, `passed_topics_to_html_strategy.go:18-23`): выравнивать `Kind()` по контрактному `kind` без префикса нельзя — стратегия перестанет применяться, и каждый отчёт получит «strategy not set» (`representer.go:36-38`). Контрактный `kind` выводит publisher — срезает префикс `report.` с `event.Kind()`. Два новых случая доставки: со списками отчёты, которые сегодня теряются с ошибкой в журнале, становятся доставляемыми — по истёкшей сессии и по сессии без единого ответа.

**8. notificationhub.** `NormalEvent` по форме не меняется: `payload []byte`, `Kind()`, `Format()`, `GetRecipient()` (`normal_event.go:13-18,53-64`). Спека задаёт провод (`content` — строка), а не домен hub: consumer преобразует `content` в байты (`[]byte(content)`); тип полезной нагрузки в домене и нотификаторах не меняется. `entities` hub не импортирует `events/v1` (depguard, Context), поэтому проверка `kind` остаётся в `NewNormalEvent` по локальным константам (`notificationhub/internal/entities/message.go:3-7`) — вместо префиксов, а значения констант отчётов становятся равны контрактным `kind`. Consumer декодирует по `event_type`: `ReportReady` → `kind` и `format` из события; `DynamicRegistrationStarted` → `report.short_password`, `text` — как сегодня, поведение уведомления о регистрации не меняется. Ошибка контракта — исход тот же, что у потребителя reporting (предупреждение для `ErrUnsupportedVersion`, ошибка для остальных, подтверждение без повторной доставки); журнал — субъект и причина, без тела: в `report_stream` идёт и отчёт с ФИО, и код регистрации. Старое сообщение в `report_stream`, прочитанное новым hub, — единственный путь потери кода регистрации при выкладке.

Имя вложения считает один метод домена — `(*NormalEvent).FileName() string`, `<kind>.<format>` (в интерфейсе `Event`, `message.go:12-17`); его вызывают оба нотификатора вместо `fmt.Sprintf` (`base/notifier.go:163`, `telegram/notifier.go:72`). Для отчётов имя меняется (сегодня `report.<…>.html`): `ReportFinishedSession` — `session_result.html`, `ReportPassedTopics` — `passed_topics.html`, формат `html`; для кода регистрации остаётся прежним — `report.short_password.text`, формат `text`. Граница с kkk.6: `contacts` передаётся как хранится в auth — `entities.NewUser` hub не меняется (`notificationhub/internal/entities/user.go:18`); `Content-Type` вложения остаётся `application/octet-stream` (`base/notifier.go:165`). До kkk.6 тема письма — значение `kind`, потому что тема ставится из `Kind()` (`base/notifier.go:144`). Поле `title` появится в `ReportReady` аддитивно, без смены версии.

**9. auth.** Publisher кодирует `DynamicRegistrationStarted{content, recipient}` вместо `DynamicRegistrationEventDTO` (`publisher.go:37-42`); `content` — тот же четырёхзначный код строкой, субъект `report.short_password`. Журнал издателя не меняется — только `kind` (`publisher.go:44`).

**10. Удаление дублей.** Живой общий DTO и четыре мёртвых файла удаляются в задаче 5.1 — последней, где на них ещё кто-то держится; после неё поиск по `.go`-коду пуст в следующих областях.

| Что | Где пусто | Что остаётся по решению |
|---|---|---|
| `toolkit/pkg/broker/nats/dto.go` | файл отсутствует; импорт `github.com/parta4ok/kvs/toolkit/pkg/broker/nats` без суффикса `/publisher` не встречается в `.go`-коде (сегодня — семь файлов). Каталог остаётся из-за подкаталога `publisher`, пакет в нём исчезает | импорты `toolkit/pkg/broker/nats/publisher` |
| `question/pkg/dto/broker_message.go` (`SessionResultPayloadDTO`, `EventDTO`) | файл отсутствует | HTTP-типы с похожими именами: `dto.SessionResultDTO` (`question/pkg/dto/session_dto.go:23-26`), `dto.UserDTO` (`auth/pkg/dto/user_dto.go`) |
| `reporting/pkg/dto/session_result_dto.go` (`SessionResultDTO`, `EventDTO`), `reporting/pkg/dto/report_event_dto.go`, `notificationhub/pkg/dto/event_dto.go` (`EventDTO`, `UserDTO`) | файлы отсутствуют; каталог `notificationhub/pkg/dto` удаляется целиком | — |
| константы `SessionResultEvent` в потребителях | декларации `reporting/internal/port/nats/consumer.go:18` и `notificationhub/internal/port/nats/consumer.go:17` удаляются | `SessionCompleteEventType` со значением `SessionResultEvent` в question — метка outbox (пункт 5) |

Альтернативы. (а) Оставить map с текстовым ключом — отвергнуто: коллизии одинаковых текстов и случайный порядок. (б) Ключ `question_id`, структура map — отвергнуто: порядок не сохраняется, а отчёту нужен определённый. (в) Конверт без `event_type` — отвергнут: потребитель не различает типы до декодирования. (г) Версия в субъекте (`sessions.result.v1`) — отвергнута: смена версии потребовала бы миграции стримов и потребителей, а поле `version` читается до декодирования. (д) protobuf для событий — отвергнут: второй формат контракта и генератор ради внутреннего JSON. (е) Доменный `SessionResult` равен типу контракта — невозможен: depguard запрещает `entities` импортировать toolkit. (ж) Хранить в outbox полезную нагрузку без конверта и собирать конверт при публикации — отвергнуто: `event_type` известен в момент завершения сессии, строка outbox — готовое сообщение. (з) Перевести хранение на `status`/`score` сейчас — отвергнуто: миграция и восстановление результата — kkk.5. (и) Проверять `kind` в hub по перечислению контракта — невозможно: `entities` hub не импортирует `events/v1`. (к) `NormalEvent` с полезной нагрузкой строкой — отвергнуто: спека задаёт провод, а не домен hub; преобразование в consumer не трогает нотификаторы. (л) Поле `occurred_at` в конверте — не добавляется по решению владельца: потребителя нет; при появлении поле добавляется аддитивно, без смены версии.

### D9: Документация и ADR

| Файл | Что меняется |
|---|---|
| `docs/question/docs.md:267-275` | структура `SessionResult` домена: `Status`, `Score`, списки — вместо `IsExpire`, `IsSuccess`, `Grade`, map с текстовым ключом |
| `question/docs/DIAGRAMS.md:134-137` | результат завершения сессии — `SessionResult{Status, Score}` вместо `SessionResult{IsSuccess, Grade}` и `SessionResult{false, "session expired"}` |
| `docs/adr/event-contract.md` (новый) | D5: версионированный конверт, где живут типы событий, как менять контракт — смену проходят все участники одним релизом при пустых outbox и стримах; расхождение метки outbox `SessionResultEvent` и `event_type` `SessionCompleted`; ошибки пакета — не словарь домена. Порядок остановки, запуска и отката — «Выкладка» — живёт здесь: файла инструкции релиза в репозитории нет и этот change его не заводит. Решение уровня системы, на которое опирается kkk.5; каталог `docs/adr` существует |
| `.agents/CODE-MAP.md:15,20` | `events` (+`v1`) — в общих пакетах `toolkit`; контракт событий NATS — в «Контракты». Карта остаётся до 30 строк |

Задачи несут документацию своей работы: карта кода обновляется вместе с пакетами (`agent-workflow`, «Карта кода»).

## Слои, домен и ошибки

**Границы слоёв.** Направление зависимостей не меняется: `entities` ← `cases` ← `ports` / `adapters`; wiring — в `pkg/application`; `entities` и `cases` не знают toolkit — исключений нет. Меняются: `toolkit/pkg/events/v1` (новый; stdlib и `github.com/pkg/errors`); `entities` question, reporting и hub — своими типами (`Status`, `Score`, списки, `GradeText()`, `FileName()`); `cases` reporting (вызов `NewSessionResult` под новую сигнатуру, `reporting_service.go:258-268`); порты `reporting/internal/port/nats` и `notificationhub/internal/port/nats` (декодирование через `events/v1`); HTTP-порт question public (`is_success`/`grade` из `Status`/`GradeText()`); адаптеры — хранилище question (конверт в outbox: `events/v1` вместо `broker/nats`), издатели auth и reporting (кодирование через контракт, интерфейс публикатора), `representer` reporting (HTML по спискам), нотификаторы hub (имя вложения — `FileName()`). Не меняются: `toolkit/pkg/broker/nats/publisher`, `toolkit/pkg/port/nats`, издатель question (публикует байты как есть, `question/internal/adapter/message_broker/nats/publisher.go:40`), `cases` question, auth и hub, `pkg/application` всех сервисов, `AGENTS.md`, `.golangci.yml`. Контракт событий нужен четырём сервисам — его место в `toolkit`.

**Доменная модель.** Машина состояний сессии, команда динамической регистрации и цепочка нотификаторов ролей не меняют; меняются правила, по которым считается и строится результат.
- **question, `Session` (машина состояний).** Состояния и переходы прежние. `CompletedSessionState` считает `Status`, `Score` и отсортированные списки `Questions`, `Answers`; инварианты — D5, пункт 4. Списки заполняются и для истёкшей сессии.
- **question, `SessionResult`.** Флаги `IsSuccess`, `IsExpire` и строка `Grade` заменяются перечислением `Status` и числом `Score`: статус и оценка — одно состояние, а не три независимых поля. `GradeText()` отдаёт прежний текст для колонки `comment` и поля `grade`.
- **reporting, `SessionResult`.** Списки по `question_id` вместо map с текстовым ключом; `Status`, `Score` вместо `Resume`; `SetMessageType()` ставит `report.session_result` без ФИО, `Kind()` остаётся `report.<kind>`. Порог сдачи здесь не появляется: reporting показывает `Status`, который посчитал question.
- **notificationhub, `NormalEvent`.** Форма не меняется (`payload []byte`); `kind` проверяется по локальным константам, их значения для отчётов совпадают с контрактными `kind`; `FileName()` считает `<kind>.<format>`.

**Модель ошибок.** Новые sentinel-ошибки — только в `toolkit/pkg/events/v1` (`ErrMalformed`, `ErrUnsupportedVersion`, `ErrEventTypeMismatch`): это ошибки пакета контракта, их читают одни потребители в `port`, домен их не видит — решение владельца о словаре не затрагивается. Все обёртки — `github.com/pkg/errors` с сохранением цепочки.

| Слой | Ошибка | Источник | Транспорт / результат |
|---|---|---|---|
| toolkit `events/v1` | `ErrUnsupportedVersion` | `version != "1"`, включая пустую (строка старого формата); проверяется первой после разбора JSON | подтверждение и предупреждение у потребителя, без повторной доставки |
| toolkit `events/v1` | `ErrMalformed`, `ErrEventTypeMismatch` | битый JSON, отсутствующее поле конверта, значение вне перечисления, несоответствие типа | подтверждение и запись ошибки у потребителя, без повторной доставки |
| question `entities` | `ErrInvalidParam` | неистёкшая сессия: ответ с `question_id` вне вопросов сессии (`completed_session_state.go:70-75`) | ошибка завершения сессии, как сегодня; для истёкшей сессии — не ошибка (D5, пункт 4) |
| reporting `entities` | `ErrInvalidParam` | `NewSessionResult`: пустой `Questions`, `status` вне перечисления, пустые идентификаторы | ошибка задачи; сообщение подтверждено при постановке (`consumer.go:79-81`) |

## Швы для тестов

Тесты пишет инженер задачи — в red-фазе того же запуска, что и реализация. Скелет с `panic("not implemented")` нужен для новых сигнатур: функции и методы `events/v1`, `GradeText()` у `SessionResult` question, `FileName()` у `NormalEvent` и в интерфейсе `Event` hub; инженер вносит скелет в red и заполняет в green, остаточные ловит гейт оркестратора (`grep`). Гарантия «журнал без тела сообщения» (D5, пункт 1) проверяется перехватом `slog` по образцу `TestSendEvent_NoRegistrationSecretsInLog` (`publisher_test.go:36-41,105-111`): в буфере нет тела сообщения, `content`, кода регистрации и ФИО — в том числе при ошибке контракта; относится к задачам 1.1, 3.1, 4.1, 5.1.

| Что | Шов | Наблюдаемое |
|---|---|---|
| `events/v1` (1.1) | `NewEnvelope`, `Marshal`, `Unmarshal`, типизированные методы | round-trip трёх типов, порядок списков сохраняется; чужая `version` и сообщение без `version` → `ErrUnsupportedVersion` — в том числе когда нет и остальных полей конверта; битый JSON, отсутствующее поле конверта (`event_type`, `payload`), значение вне перечисления → `ErrMalformed`; несоответствие `event_type` методу → `ErrEventTypeMismatch`; текст ошибки пакета не содержит тело и его фрагменты |
| Домен question (вся логика; 2.1) | `NewCompletedSessionState` с двумя вопросами одного текста; истёкшая сессия; сессия без ответов; истёкшая с ответом на вопрос вне сессии | два элемента `Questions` с разными `question_id`; `expired`, `Score = 0`, списки заполнены, чужой ответ в `Answers` не попадает и ошибки нет; без ответов `Answers` пуст; `passed`/`failed` по порогу; порядок 2, 10, 37; `GradeText()` — `"75.00 percents"`, `"session expired"` |
| Форма результата в HTTP (2.1) — характеристический | обработчики question public; существующие `TestGetAllCompletedUserSessions_RegularSessions`, `TestGetAllCompletedUserSessions_DanglingAnswer` (`completed_sessions_test.go:159,:87`) не правятся; регресс `is_success`/`grade` для сданной и истёкшей | `is_success: true`, `grade: "75.00 percents"`; `is_success: false`, `grade: "session expired"`; `completed_sessions` — 200, чужой ответ пропущен с предупреждением |
| Домен reporting (3.1) | `entities.NewSessionResult(…)` со списками | пустой `Answers` допустим, пустой `Questions` и `status` вне перечисления — ошибка; `SetMessageType()` → `report.session_result` |
| HTML reporting (3.1) | `representer.NewRepresenter()` + `NewSessionResult(…)`, затем `SetMessageType()` — как в `eventProcessing` (`reporting_service.go:296-302`); без него стратегии нет (`representer.go:36-38`) | два вопроса одного текста присутствуют оба, ответ у каждого свой, порядок равен списку; без ответа — «Ответ не дан»; истёкшая — «Время истекло» |
| Cases reporting, `DeliverySessionResult` (3.1) | `cases.NewReportingService(…)` с моками `MessageBroker`, `AuthClient`, `QuestionClient` (`reporting/internal/cases/testdata`) и настоящим репрезентером; вход — результат с пустым `Answers` и с `expired` | `ReportEvent` вызван один раз в каждом случае, `Kind()` события — `report.session_result`; существующий `reporting_service_delivery_test.go:136-138` переносится на новый конструктор |
| Consumer reporting (3.1) | `HandleMessage`: изолированно — `nats.Msg` с телом сообщения и мок `port.Service`; L1 — ниже | корректное событие → `DeliverySessionResult` с декодированным результатом; без `version`, чужая `version`, битое → сервис не вызан; при ошибке контракта в журнале субъект и причина, без тела |
| Hub (4.1) | consumer: мок `MessageService`, на вход — `nats.Msg` с конвертом, собранным `events/v1`; домен: `NewNormalEvent` и `FileName()`; письмо: внутренний тест пакета `base` для `createEmailWithAttachment` (`base/notifier.go:136`); Telegram — только через `FileName()`: `NewTelegramNotifier` при создании звонит в Telegram (`telegram/notifier.go:35-36`) | `ReportReady` → `Kind()` равен `kind` события, `Format()` — `format`, `Payload()` — байты `content`; `DynamicRegistrationStarted` → `report.short_password`, `text`; без `version` и чужая `version` → подтверждение с предупреждением, сервис не вызан; битое → подтверждение с ошибкой, сервис не вызан; журнал без тела; `FileName()` — `session_result.html`, `passed_topics.html`, `report.short_password.text`; в письме тема — `Kind()`, имя вложения — `FileName()` |
| Издатели reporting и auth (5.1) | адаптер принимает интерфейс `{Publish(ctx, subject, []byte) error}` вместо `*publisher.Publisher` — эквивалентную замену вносит инженер задачи | субъекты `report.session_result`, `report.passed_topics`, `report.short_password`; тело читается как `ReportReady` / `DynamicRegistrationStarted`; у `ReportReady` `kind` — без префикса `report.`; в журнале нет `content` и кода регистрации |

**L1 (`KVS_TEST_L1`, стенд: `TEST_PG_CONN`, `TEST_NATS_CONN`).**

| Что | Шов | Наблюдаемое |
|---|---|---|
| Outbox question (2.1) | `makeDB` (`question/internal/adapter/storage/postgres/storage_test.go:32`), `StoreSession` завершённой сессии | `kvs.outbox.payload` читается через `events/v1`: идентификаторы, статус, оценка; метка `kvs.outbox.type` — `SessionResultEvent` |
| Издатель question (тест есть — переписывается в 2.1) | `question/internal/adapter/message_broker/nats/publisher_test.go` (`:16,53,74`): полезная нагрузка собирается `NewEnvelope` + `Marshal`, прочитывается `Unmarshal` + `SessionCompleted()` | тело на `sessions.result` читается контрактом; издатель публикует байты как есть и не меняется |
| Consumer reporting (3.1) | `HandleMessage` с `nats.Msg` из реального pull-потребителя (in-memory stream, `Fetch`) + мок `port.Service` | чужая `version`, сообщение без `version`, битое → сервис не вызан, повторной доставки нет (второй `Fetch` ждёт до таймаута) |
| Издатель auth (5.1) — ассерты журнала характеристические, сохраняются без смягчения | `TestSendEvent_NoRegistrationSecretsInLog` (`auth/internal/adapter/message_broker/nats/publisher_test.go:32`): ассерты журнала (`:105-111`) остаются, разбор сообщения (`:96-103`) переписывается на `DynamicRegistrationStarted()` | в журнале нет кода регистрации (вместе с base64-формой) и контактов; тело читается контрактом |

**L2 (`KVS_TEST_L2`).** Новых сценариев часть не добавляет: истёкшая сессия и сессия без ответов на стенде с живым notificationhub означают реальные отправки. Существующие сценарии, идущие через события, остаются зелёными (7.1): `TestCompleteSession`, `TestCompleteSessionTwiceFailure`, `TestCompleteStudentWorkflowWithLinkedID`, `TestCompleteStudentWorkflowWithTelegramLinkedID`, `TestCompleteSessionWithExpiredTime` (`test/l2/question_l2_test.go:131,218,827,1078,1246`), `TestMentorGetPassedTopicsReport` (`:1782`).

## Порядок реализации и паттерны

Одна задача — один запуск инженера: тесты (red) и реализация (green) в одном запуске, на выходе зелёные `go build ./...`, `go vet ./...`, unit-тесты, `task lint` и отчёт в bd. Порядок 1 → {2, 3, 4} → 5 → 6 → 7: **1. Toolkit** (контракт) → **2. question**, **3. reporting**, **4. notificationhub** (потребители и домены) → **5. Издатели и удаление общего DTO** → **6. Документация** → **7. Проверка**. Нумерация задач — по `tasks.md`.

- Группы 2–4 независимы по файлам (`question/`, `reporting/`, `notificationhub/`) и после группы 1 могут идти параллельными полосами: общий у них только `toolkit/pkg/events/v1`, который после 1.1 не меняется.
- Компилируемая единица — домен и все, кто читает его поля: в question домен, хранение и HTTP-порт меняются в одной задаче (2.1); в reporting — домен, cases, HTML-стратегия и consumer (3.1). Издатель reporting от полей результата не зависит (`Kind()`, `Format()`, `Payload()`, `Recipient()`) и идёт вместе с издателем auth и удалением общего DTO (5.1) — после 2.1, 3.1 и 4.1, которые снимают остальные зависимости от `dto.go`.
- Группы 2–4 зелёны на выходе каждой задачи, но рассогласованы между собой внутри PR: после 2.1 и до 5.1 продюсеры и потребители событий говорят на разных форматах — на стенде в этом окне отчёты по сессии не формируются. L2 проверяет HTTP-ответы, а не доставку (Context), поэтому CI на промежуточных пушах остаётся зелёным; один релиз — в «Выкладке».
- Ориентир на запуск — до 4M токенов; 2.1 и 3.1 — крупнейшие задачи, каждая объединяет домен с его потребителями.

**Паттерны.** Новых паттернов нет — одобрение владельца не требуется. Разбор события по `event_type` — три типизированных метода конверта, без реестра и диспетчера. options не применяется; command и factory — auth: команда динамической регистрации и `CommandFactory` не меняются; state — question: машина состояний сессии не меняется, `CompletedSessionState` считает `Status` и `Score`; chain of responsibility — notificationhub: цепочка нотификаторов не затрагивается.

## Risks / Trade-offs

- **Контракт событий несовместим в обе стороны** → все четыре сервиса выкладываются одним релизом при пустых outbox и стримах («Выкладка»); несоблюдение — потеря отчётов и кодов регистрации без повторной доставки.
- **Отчёты по истёкшим сессиям и по сессиям без единого ответа начинают приходить менторам** → изменение поведения, видное получателю; сегодня эти отчёты теряются молча. Подтверждено владельцем 2026-12-23; шаблон уже предусматривает статус «Время истекло».
- **Тема письма и имя вложения меняются** → тема — `session_result` или `passed_topics` вместо `report.session_result_<ФИО>` (тема ставится из `Kind()`, `base/notifier.go:144`), вложение — `session_result.html`. До kkk.6 ментор различает отчёты по вложению, а не по теме; тема письма — kkk.6 (`reporting-notification-resilience`).
- **Строки outbox старого формата; выкладка — вручную** → записанные до релиза строки не имеют `version`: новый потребитель подтверждает их с предупреждением, отчёт не формируется; выкладка — при пустом outbox. Порядок остановки, запуска и отката и проверка очереди задач reporting ничем не автоматизированы: нарушение видно только по потерянным отчётам и кодам, единственный след — предупреждение в журнале потребителя. Предлагается принять — подтвердить на гейте владельца: порядок живёт в ADR `docs/adr/event-contract.md` (D9). Метка `kvs.outbox.type` (`SessionResultEvent`) расходится с `event_type` (`SessionCompleted`) и не переименовывается: переименование заблокировало бы публикацию старых строк.
- **Очередь задач reporting не дренажируется при остановке** (`study_platform-50a.6`, P1) и consumer читает стрим до готовности auth (`study_platform-50a.7`, P1) → до их исправления выкладка держится проверкой по журналу и порядком запуска («Выкладка»); сами баги — вне change.
- **Простой: вопрос остановлен от первого шага до запуска** → активные сессии истекают по часам, вход и завершение сессий недоступны; выкладывать вне активных сессий.
- **Два регрессионных теста части 1 лежат на переписываемом коде** → `TestGetAllCompletedUserSessions_DanglingAnswer` — характеристический в 2.1 (инвариант D5, пункт 4); `TestSendEvent_NoRegistrationSecretsInLog` переписывается в 5.1 — в том же запуске, что издатель, с сохранением ассертов журнала.
- **Hub не имеет тестов; часть сценариев на стенде не воспроизводится** (чужая версия события, два вопроса с одинаковым текстом, сессия без ответов, истёкшая сессия) → тесты hub пишутся по швам с нуля, потребитель и письмо проверяются без живой доставки; сценарии вне стенда проверяются изолированно и на L1, перечень проверенного записывается в bd.

## Выкладка

- **Четыре сервиса — одним релизом, смешанные версии не поддерживаются.** Миграций стримов и потребителей NATS нет: субъекты `sessions.result`, `report.session_result`, `report.passed_topics`, `report.short_password` попадают под существующие фильтры `sessions.*` и `report.>` (`main.go:147,156-165`); миграций базы нет. Исход сообщения при смешении версий: старый reporting подтверждает конверт question молча — отчёт потерян (`reporting/internal/port/nats/consumer.go:50-51,82-86`); старый hub — `payload`-объект не читается как `[]byte`, подтверждение с ошибкой в журнале (`notificationhub/internal/port/nats/consumer.go:44-50`); новый reporting и новый hub подтверждают сообщение старого формата (без `version`) с предупреждением — `ErrUnsupportedVersion`.
- **Принцип: зависимость жива, пока есть работа.** Сервис останавливается только после того, как его потребитель доработал. auth нужен каждой задаче reporting (consumer подтверждает сообщение при постановке задачи — Context), поэтому auth не останавливается раньше reporting; порядок запуска и отката — тот же принцип в обратную сторону. Порядок записывается в ADR `docs/adr/event-contract.md` (D9): файла инструкции релиза в репозитории нет.
- **Остановка — по порядку.**

  1. question. При работающем старом question — в `kvs.outbox` нет строк с `published = FALSE`; неопубликованные строки публикует опросчик старого question (`application.go:269-296`), поэтому условие выполнимо только до остановки. Остановить старый question, повторить проверку; при найденной строке — запустить, дождаться пустого outbox, остановить снова. auth, reporting и hub продолжают работать.
  2. reporting и auth — вместе. Старый reporting при живом auth выбирает `session_stream`: у `session-consumer` нет непоставленных (`num pending`) и доставленных без подтверждения (`num ack pending`) сообщений и очередь задач reporting пуста (проверка — ниже). Остановить старые reporting и auth.
  3. notificationhub. Старый hub дочитывает `report_stream`: у `report-consumer` нет `num pending` и `num ack pending`. Остановить старый hub.

  Оба потребителя проверяются командой `nats consumer info <стрим> <потребитель>`. Проверки имеют смысл только при остановленных продюсерах: сообщение, опубликованное позже, останется старого формата.

- **Очередь задач reporting пуста — проверка по журналу.** Очередь — буфер канала `ReportingService.tasks`, снаружи не видна: `nats consumer info` показывает подтверждения, а не выполнение (Context). После последнего `Received message` (`reporting/internal/port/nats/consumer.go:34`) выдержать больше таймаута задачи `reporting.async_timeout` (`reporting/internal/adapter/config/config.go:133-134`) при живых auth и reporting; новых `Received message` нет; за это время нет записей Error (`get linked users with auth client failure`, `DeliverySessionResult`, `sending report event was failed` — `reporting_service.go:244,289,315`); каждой записи `Received message` с субъектом `sessions.result` соответствует исход — `Message published successfully` (`toolkit/pkg/broker/nats/publisher/pub.go:77`) или `student has no recipient, session report skipped` (`reporting_service.go:239`). Найденная ошибка — отчёт по этой задаче потерян, разбирать до остановки auth. Дренаж очереди при `Stop()` — баг `study_platform-50a.6` (P1); до его исправления пауза держится вручную.
- **Запуск — по порядку.** auth → дождаться готовности (`GET /health/ready`) → reporting и notificationhub → question. Compose не задаёт зависимость reporting от auth (`docker-compose.yml:190-194`), consumer стартует вместе с HTTP-портом и читает `session_stream` до готовности auth (`study_platform-50a.7`): событие, взятое в этом окне, теряется. question — продюсер — запускается последним.
- **Простой.** question остановлен от шага 1 до запуска новых образов: вход и завершение сессий недоступны, активные сессии истекают по часам (`active_session_state.go:59`) — вернувшийся после выкладки студент получит «session expired».
- **Несоблюдение условия.** Каждое сообщение старого формата, не потреблённое к моменту переключения, новый потребитель подтверждает и не обрабатывает: отчёт по сессии не формируется, письмо с отчётом и код регистрации не отправляются, повторной доставки нет. Для пользователя: ментор не получает отчёт по завершённой сессии, регистрирующийся — код.
- **Откат — тот же порядок.** Остановить новые образы так же: question (outbox пуст) → reporting и auth (нули `session-consumer`, очередь задач пуста) → notificationhub (нули `report-consumer`). Запустить прежние: прежний auth готов → прежние reporting и notificationhub → прежний question. Сообщения нового формата, не потреблённые к переключению, прежние сервисы теряют (исходы — в первом пункте).

## Трассировка

Сокращения: `EC` — `specs/event-contract/spec.md`, `QHA` — `specs/question-http-access/spec.md`, `PR` — `proposal.md`. Названия требований и сценариев — как в дельтах; все перечисленные требования и сценарии в дельтах есть. Нумерация задач — по `tasks.md`.

| Требование / сценарий | Решение | Группа; задачи |
|---|---|---|
| `EC` «Единый версионированный контракт»: «Событие читается по контракту», «Строка outbox без версии», «Битое событие» | D5 (1, 5, 7–8) | 1; 1.1 (пакет) — 3.1 (потребитель reporting) — 4.1 (hub, все три сценария) |
| `EC` «Единый версионированный контракт»: «Дубликаты отсутствуют» | D5 (1, 10) | 5.1 (`git grep`) |
| `EC` «Событие завершения сессии»: «Одинаковые тексты вопросов», «Просроченная сессия», «Сессия без единого ответа», «Ответ на вопрос вне сессии» | D5 (2–5, 7) | 2.1 (домен, outbox — L1); отчёт — 3.1 |
| `EC` «Порядок списков события»: «Порядок вопросов» | D5 (3) | 1.1 (round-trip сохраняет порядок), 2.1 |
| `EC` «Отчёт по сессии строится по спискам события»: «Вопрос без ответа», «Отчёт по истёкшей сессии» | D5 (7) | 3.1 |
| `EC` «Событие готовности отчёта»: «Уведомление по контакту», «Субъект отчёта по сессии», «Тема письма» | D5 (2, 6–8) | 3.1 (`SetMessageType`), 5.1 (субъект и `kind` издателя), 4.1 (вложение, тема) |
| `EC` «Событие динамической регистрации»: «Код регистрации доставляется», «Текстовое уведомление» | D5 (2, 8–9) | 1.1 — 4.1 (уведомление) — 5.1 (издатель) |
| `QHA` «Форма результата сессии в HTTP»: «Сданная сессия», «Истёкшая сессия» | D5 (4) | 2.1 |
| `PR`: документация и ADR | D9 | 6.1–6.2 |

Вне спеки: правило «журнал без тела сообщения» (D5, пункт 1) — тесты в 1.1, 3.1, 4.1, 5.1; пакетальный характер ошибок `events/v1` (решение владельца о словаре) и порядок выкладки — ADR в задаче 6.2; проверка «Дубликаты отсутствуют» — командой `git grep` в задаче 5.1 и на гейте 7.1; проверка сценариев вне стенда — 7.1.
