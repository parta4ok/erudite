# Design: unify-contracts

## Context

Мотивация — в `proposal.md` (Why). Здесь только состояние, которое определяет решения. Все утверждения сверены с кодом на `4dc65c4`; правки по критике раунда 1 сверены на `eea5a61` (код между коммитами не менялся); посылки про swag — экспериментом на копии репозитория вне рабочего дерева (отмечено «проверено», результат — в D8). Пути относительны к корню репозитория.

**Модель ошибок HTTP.** Тело ошибки пишут в двух формах. Middleware — через единственную функцию toolkit: `httpx.WriteError(w, status, msg)` пишет `{"status_code","err_msg"}` (`toolkit/pkg/httpx/error.go:8-17`); её вызывают интроспекция (`toolkit/pkg/middleware/introspection.go:51,61,64`) и `requireRights` (`toolkit/pkg/port/http/http_port.go:137,141`). Обработчики — четырьмя копиями `errProcessing` (`auth/internal/port/http/public/server.go:763-793`, `question/internal/port/http/public/server.go:418-446`, `question/internal/port/http/private/server.go:141-165`, `reporting/internal/port/http/public/server.go:107-133`) через три `ErrorDTO` с `json:"error_message,omitempty"` (`auth/pkg/dto/error_dto.go:14`, `question/pkg/dto/error_dto.go:14`, `reporting/pkg/dto/error_dto.go:14`). Ключ исчезает при пустом сообщении, тексты обёрток уходят клиенту: в 404 и 500 — вместе с текстом драйвера БД (`question/internal/adapter/storage/postgres/storage.go:368,373`), ветки в копиях разные: в reporting нет 403, в question `accessor.ErrAssertion` → 403 (`question/.../server.go:428`; недостижимо — claims ставит middleware). Роутер на неизвестный путь отвечает текстом chi по умолчанию (`404 page not found`), не JSON.

Коды на текущем коде:

| Случай | Сегодня | Где |
|---|---|---|
| signin: успех | 201 | `auth/.../http/public/server.go:173` |
| signin: неизвестный пользователь | 404 (`ErrNotFound`) | `auth/internal/cases/command/signin_command.go:51-57` → `auth/.../storage.go:118-119` → `server.go:777-778` |
| signin: неверный пароль | 500 (`ErrInvalidPassword` не мапится; сваггер объявляет 401) | `signin_command.go:67-72`, `server.go:114,770-781` |
| `passed-topics` | 200, пустое тело | `reporting/.../http/public/server.go:104` |
| очередь задач reporting заполнена | запрос блокируется (в `select` нет `default`) | `reporting/internal/cases/reporting_service.go:202-209` |
| `ErrForbidden` в обработчике reporting | 500 | `reporting/.../server.go:114-121` |
| повторное завершение сессии | 500 (`ErrInvalidState` без маппинга) | `question/internal/entities/completed_session_state.go:52-54` → `question/.../server.go:425-434` |
| ответ без `question_id` | 400 (ошибка `NewUserAnswer` переоборачивается в `ErrInvalidParam`) | `question/.../server.go:286-293`, `question/internal/entities/user_answer.go:11-13` |
| тема без вопросов | 400 (`ErrInvalidParam`) | `question/internal/entities/init_session_state.go:33-35` |

**gRPC auth.** `Introspect` возвращает статус-коды (`auth/internal/port/grpc/private/server.go:37,47,49,57`); остальные четыре RPC возвращают ответ с `Error{message}` и `nil`-ошибкой (`:86-90,:98-102,:110-114,:123-127` и далее в каждом методе). Поля в PascalCase (`api/grpc/v1/auth.proto:33-50`; `Recipient`/`Student`/`Error` — `:52-56`, `Group`/`Error` — `:65-68`, `User`/`Error` — `:75-78`). Потребители разбирают текст: непустое `Error.message` → `ErrInternal` (`reporting/internal/adapter/auth_service/auth.go:80-85,:127-133,:181-187,:219-225`). Клиент toolkit — обёртка без маппинга (`toolkit/pkg/auth/client/client.go:19-45`); значения по умолчанию он подставляет только при пустом списке опций (`:19-25`), поэтому тест с `bufconn` обязан передавать учётные данные вместе с диалером (`reporting/.../auth_service/auth_test.go:66-85`). Конструктор в этом change не меняется (Non-Goals), поэтому новые тесты клиента идут через loopback-слушатель и `client.New` без опций. Оба адаптера интроспекции различают отказ аутентификации по `status.Code` (`question/internal/adapter/introspector/auth_service/auth.go:52`, `reporting/internal/adapter/auth_service/auth.go:246`); middleware отвечает 401 только по `errors.Is(err, ErrUnauthorized)`, прочее — 500 (`toolkit/pkg/middleware/introspection.go:60-65`).

**События.** Живой контракт один — `toolkit/pkg/broker/nats/dto.go:5-47`: конверт `EventDTO{event_type, payload}` без версии; отчётные события несут `payload []byte` (в JSON — base64) и ключ `recipient.Name` с заглавной буквы (`:25,31`). Полезная нагрузка результата ключируется текстом вопроса (`question/internal/entities/completed_session_state.go:84-93`, `reporting/internal/entities/session_result.go:20-21`), рендер итерирует map (`reporting/internal/adapter/representer/session_result_to_html_strategy.go:71-79`). Ещё четыре файла мертвы: `question/pkg/dto/broker_message.go`, `reporting/pkg/dto/session_result_dto.go`, `reporting/pkg/dto/report_event_dto.go` (пустой), `notificationhub/pkg/dto/event_dto.go` (пакет никто не импортирует).

Субъект отчёта по сессии — `report.session_result_<ФИО студента>` (`reporting/internal/entities/session_result.go:90-101`); тем же значением hub проверяет тип (`notificationhub/internal/entities/normal_event.go:26-28`), ставит тему письма и префикс имени вложения (`notificationhub/internal/adapter/notifier/mail/base/notifier.go:144,163`, `.../telegram/notifier.go:72`). Стрим `report.>` покрывает субъект целиком (`toolkit/nats/migrations/cmd/main.go:156-165`), `MaxDeliver = -1` у потребителя (`:150,176`). Старые потребители на незнакомый формат отвечают по-разному: consumer reporting подтверждает событие с незнакомым `event_type` молча — ветка `default` (`reporting/internal/port/nats/consumer.go:50-51,82-86`); consumer hub читает `payload` как `[]byte` (`toolkit/pkg/broker/nats/dto.go:25`) и на объект в этом поле падает при разборе (`notificationhub/internal/port/nats/consumer.go:44-50`). Событие о динамической регистрации: субъект `report.short_password`, `format: "text"`, полезная нагрузка — четырёхзначный код (`auth/internal/cases/command/dynamic_registration_command.go:102,112`, `auth/internal/adapter/message_broker/nats/publisher.go:37-54`).

Конверт `SessionResultEvent` собирается при завершении сессии и хранится в `kvs.outbox.payload` целиком (`question/.../storage/postgres/storage.go:894-938`). Метка в `kvs.outbox.type` — `SessionResultEvent` (`:933`, `question/internal/entities/event/session_complete_event.go:9`); чтение падает целиком на неизвестной метке (`storage.go:977-992`), flush удаляет только опубликованные строки (`:1071-1073`).

**Результат сессии.** Вопросы в `CompletedSessionState` держатся в map (`completed_session_state.go:20`), `GetQuestions()` итерирует map (`:117-124`); порядок показа при старте не сохраняется, из БД вопросы грузятся `ORDER BY q.question_id` (`storage.go:512-513`). Истёкшая сессия даёт результат без вопросов и ответов (`completed_session_state.go:57-62`), reporting его отклоняет (`reporting/internal/entities/session_result.go:53-59`), а сообщение к этому моменту уже подтверждено (`reporting/internal/port/nats/consumer.go:79-81`) — отчёт теряется, в журнале остаётся ошибка задачи. То же при завершении без единого ответа. Шаблон отчёта уже предусматривает отсутствие ответа («Ответ не дан», `session_result_to_html_strategy.go:463-469`).

**Правила импортов.** Depguard (`.golangci.yml:34-84`): `entities` и `cases` не импортируют toolkit (исключение для `cases` — `toolkit/pkg/tracer`); для `toolkit/**` правил нет; `port` и `adapter` импортируют toolkit. Видимость Go не позволяет `toolkit/` импортировать `*/internal/entities`. У каждого сервиса и каждого пакета toolkit свои sentinel-ошибки с совпадающими текстами (`auth/internal/entities/errors.go:6-12`, `question/internal/entities/errors.go:8-13`, `reporting/internal/entities/errors.go:8-12`, `notificationhub/internal/entities/errors.go:6-7`; в toolkit — `middleware.ErrUnauthorized`, `toolkit/pkg/middleware/introspection.go:14`, `accessor.ErrAssertion`, `toolkit/pkg/accessor/accessor.go:17`, и по одному набору в каждом транспортном пакете).

**Swagger и тесты контракта.** Перепутанность спецификаций question устранена PR #106 (`b325429`): public — `/topics`, `/start_session`, `/{session_id}/complete_session`, `/completed_sessions`; private — `/passed_topics`. Охрана — `question/internal/port/http/tests/swagger_contract_test.go`: пути в спецификации равны `Routes()` (строки 32, 46) и регенерация задач question байт-в-байт (`TestSwagGenTasksReproduceCommittedSpecs`, `:150-182`; без `swag` в `PATH` пропускается, поэтому в CI не работает). Auth и reporting не покрыты. В auth все девять `@Router` содержат префикс `/auth/v1` при `basePath: /auth/v1` (`auth/.../server.go:117-807`) — путь в UI удваивается; аннотации не обновлены после смены путей и кодов (signin объявлен как 201 и 401 — `:112-114`; `ErrorDTO` объявляет `error_message`). Область разбора swag — только каталог сервиса из-за `cd` в задачах (`taskfile.yml:161,168,175,182`); при `--parseDependency=false` внешние пакеты не загружаются (swag v1.16.4: `packages.go:537-575`; обход — только по `--dir`, `parser.go:1882-1897`), поэтому тип из toolkit с текущими флагами не виден.

**Генераторы.** Коммитнутые генераты сделаны версиями: `protoc v5.29.3`, `protoc-gen-go v1.36.6` (`api/grpc/v1/auth.pb.go:2-4`), `protoc-gen-go-grpc v1.5.1` (`api/grpc/v1/auth_grpc.pb.go:2-4`); спецификации — swag v1.16.4 (`swagger_contract_test.go:149`). Текущими командами taskfile все четыре спецификации воспроизводятся байт-в-байт (проверено, два прогона). Задачи: `grpc:generate` (`taskfile.yml:8-12`, алиас `proto`), `swag_gen` (`:134-184`, алиас `swagger`).

**CI после kkk.2.** `setup-environment` ставит только Go и Task (`.github/actions/setup-environment/action.yml:26-32`), но требует секреты `mail-password` и `tg-bot-token` и пишет `.env` (`:8-13,:17-24`): `protoc`, оба плагина и `swag` в CI отсутствуют. `build-services` собирает образы из коммитнутых генератов (`dockerfile:12,19,23,27,31`), `test-l2` ждёт его (`needs: build-services`, `.github/workflows/ci.yml:87`). Ограничители нового job: `test/ci` ждёт ровно одно место загрузки `.env` в `ci.yml` (`test/ci/env_export_test.go:31-32`) и запрещает выражения `${{ … }}` в тексте `run:` (`test/ci/env_secret_test.go:225-234`).

**Стенд.** В профиле `l2` notificationhub живой, секреты реальные (`docker-compose.yml:163-166`): каждое завершение сессии студента с ментором — реальная отправка.

**Соседние changes.** Три вещи спланированы дважды; границы — в Goals / Non-Goals и в D5.

| Что | Здесь | В соседнем change |
|---|---|---|
| `SessionResult{Status, Score}` | домен и событие (D5) | `question-session-domain` (kkk.5): хранение, порог — `design.md` D5, D6, `tasks.md:14-15` |
| нормализация ключей контактов, MIME-тип, тема письма | только контракт (D5) | `reporting-notification-resilience` (kkk.6): `design.md:31-37`, `tasks.md:22-23` |
| 202 на `passed-topics` | вводится здесь (D3) | kkk.6: `tasks.md:29` — ассерт остаётся как регрессия |

## Goals / Non-Goals

**Goals:**

- Одна модель ошибок на транспорт: в HTTP — единый envelope и одна таблица «ошибка домена → статус», в gRPC — статус-коды и маппинг в одном месте (клиент toolkit).
- Один версионированный контракт событий; полезная нагрузка результата идентифицируется `question_id`, порядок списков определён.
- Спецификации OpenAPI описывают те пути, коды и тела, которые сервисы реально отдают, и пересобираются без диффа.
- Дрейф генерируемых контрактов ловится CI, а не ревью.

**Non-Goals** (закреплены за другими changes):

- Хранение результата сессии (колонки `status`, `score`, порог `pass_score`), восстановление сессий, состояние outbox вместо флага — `question-session-domain` (kkk.5: `design.md`, D5 и D6; `tasks.md:14-15`). Здесь `Status`, `Score` и списки по `question_id` вводятся в домене и событии; хранение не меняется (`is_passed`, `comment`), `DefaultBorderResult` остаётся. При планировании kkk.5 в его задачу 2.2 ставится пометка «частично сделано kkk.3».
- Нормализация ключей контактов, MIME-тип вложения, тема письма, режим `sink` стенда — `reporting-notification-resilience` (kkk.6: `design.md:31-37`, `tasks.md:22-23`). `[З5]`
- Поведение динамической регистрации (kkk.10): `DynamicRegistrationStarted` описывает то, что уже передаётся.
- Проверка `aud` в JWT-провайдере — `complete-authorization`, задача 4.4 (закрывает `study_platform-ckq`): это выпуск токенов в auth, к gRPC-клиенту она не относится; перенос в D2 создал бы вторую копию.
- Подтверждения потребителей (ack/nak уходят в toolkit в kkk.6): здесь меняется только декодирование.
- Версияирование HTTP (`/v2`), обратная совместимость, богатая модель gRPC-ошибок (`status.WithDetails`).
- Полная актуализация документации (`rewrite-docs`): обновляются только утверждения, которые change делает ложными (D9).
- Дефекты и замечания вне спеки change — эпик багов `study_platform-50a` (решение владельца 2026-12-23), отдельными PR: паника `StoreUser` при недоступной БД (`auth/internal/adapter/storage/postgres/storage.go:245-254`, `study_platform-3z8`); вызов метода у nil-интерфейса в `complete_session` (`question/internal/port/http/public/server.go:473-484`, `study_platform-iu1`); конструктор клиента toolkit — значения по умолчанию только без опций (`toolkit/pkg/auth/client/client.go:19-25`, `study_platform-ao3`) и обёртка без sentinel в нём же (`:29`, `study_platform-rw2`) — конструктор change не меняет; запись кода регистрации и контактов в журнал издателем auth (`auth/internal/adapter/message_broker/nats/publisher.go:44`, `study_platform-qey`) — publisher меняет форму события (D5, пункт 9), журнал — нет. Поглощённый изменением баг закрывает тестировщик со ссылкой на PR: так снимается пункт 1 `study_platform-e72` (D1, пункт 2). Потерянные отчёты по истёкшим сессиям закрываются задачами 6.3–6.4, если владелец подтвердит `[З8]`.
- Перебор имён пользователей по времени ответа signin: неизвестное имя возвращается без сравнения хэша, неверный пароль — с ним (`auth/internal/cases/command/signin_command.go:51-72`). З1 закрывает перебор по коду и телу ответа, не по времени; холостое сравнение хэша — `complete-authorization` (kkk.4).

## Решения владельца

Девять вопросов заданы владельцу 2026-12-23 (комментарий «Мемо архитектора (исследование) — kkk.3», раздел 7); и в тот же день решены явным ответом «по всем рекомендациям»; З4 (исключение в правиле импортов) и З9 (внешняя загрузка в CI) одобрены отдельно. Дизайн написан по этим вариантам. Фрагменты, которые меняет замена решения, помечены `[Зn]` и перечислены в последнем столбце: замена одного решения меняет только их. Для З4 запасной вариант (Б) описан рядом с основным (D1, пункт 2; D2, пункт 4), чтобы отказ не потребовал переписывать дизайн. Те же пометки стоят в «Трассировке» и «Порядке реализации».

| № | Вопрос | Рекомендуемый вариант и альтернативы | Статус | Где в дизайне |
|---|---|---|---|---|
| З1 | Код отказа signin при неверных учётных данных | **А** — неизвестный пользователь и неверный пароль получают один код 401 с одинаковым телом: команда signin возвращает `ErrInvalidPassword` и для неизвестного пользователя, в таблицу добавляется строка `ErrInvalidPassword → 401`. Сегодня 404 и 500; разница ответов позволяет проверять существование имён. Альтернативы: **Б** — оба случая 400; **В** — оставить как есть. | подтверждено владельцем 2026-12-23 | D1 (пункты 1, 7), D8 (пункт 5), «Доменная модель», «Модель ошибок», «Контрактный диф для фронтенда» |
| З2 | Объём переименования в `username` | **А** — переименовать и то, что выпало из спеки: `students[].name → username` (`GET /auth/v1/groups`, `GET /auth/v1/mentor-groups`), `linked_id → mentor_id` (`PUT /auth/v1/add-group`, `GET /auth/v1/groups`; в proto `Student.name → username`). Альтернатива: **Б** — только четыре DTO из спеки. | подтверждено владельцем 2026-12-23 | D2 (пункт 1), D7, «Контрактный диф для фронтенда» |
| З3 | Форма результата сессии в HTTP | **А** — публичный ответ прежний: `is_success` и `grade` вычисляются из `Status`/`Score`, строки те же. Альтернатива: **Б** — HTTP тоже переходит на `status`/`score` (новое требование в `question-http-access`). | подтверждено владельцем 2026-12-23 | D5 (пункт 4), «Доменная модель», «Контрактный диф для фронтенда» |
| З4 | Общий словарь ошибок в toolkit | **А** — пакет `toolkit/pkg/apperr` с общими sentinel-ошибками; `entities/errors.go` сервисов объявляют те же имена как ссылки на него, поэтому `errors.Is` в коде и тестах не меняется. В depguard список `entities` получает `toolkit/pkg/apperr`, в `AGENTS.md` — исключение «словарь ошибок сквозной, как трассировка». Это не новый паттерн (та же модель sentinel + `pkg/errors`), но новое исключение в правиле, закреплённом kkk.2 (решение З3 того change). **Б** (запасной, без смены правил) — тип таблицы в toolkit, таблица на сервис, перевод sentinel-ошибок в двух gRPC-адаптерах. | одобрено владельцем 2026-12-23 | D1 (пункты 1–2, 9), D2 (пункты 3–5), D9, «Границы слоёв», «Модель ошибок», «Швы для тестов», «Порядок реализации» (цикл A) |
| З5 | Граница с kkk.6 | **А** — kkk.3 делает только контракт: `contacts` передаётся как хранится, `content` строкой, имя вложения `<kind>.html`; нормализацию ключей, MIME-тип и тему письма делает kkk.6. Альтернатива: **Б** — kkk.3 нормализует ключи у производителей и меняет MIME-тип (проверить доставку в L2 нельзя без sink, который появится только в kkk.6). | подтверждено владельцем 2026-12-23 | Non-Goals, D5 (пункт 8), Risks / Trade-offs |
| З6 | Ответы роутера на неизвестный путь и неверный метод | **А** — в `toolkit/pkg/port/http` обработчики `NotFound`/`MethodNotAllowed` пишут тело через `httpx.WriteError`. Альтернатива: **Б** — не делать, сообщить фронту. | подтверждено владельцем 2026-12-23 | D1 (пункт 8), D4, «Границы слоёв», «Модель ошибок», «Контрактный диф для фронтенда» |
| З7 | Старые поля `login`/`name` в запросе | **А** — игнорировать (как делает стандартный декодер), сценарий в спеке записать точно. Альтернатива: **Б** — отклонять любое неизвестное поле с 400 (строгий контракт, но 400 на любом лишнем поле у всех клиентов). | подтверждено владельцем 2026-12-23 | D7, «Контрактный диф для фронтенда», Migration Plan |
| З8 | Отчёт по сессии: порядок вопросов и два новых случая доставки | Порядок — **А**: по возрастанию числового `question_id` (совпадает с порядком загрузки из БД). Альтернативы: **Б** — в порядке ответов пользователя; **В** — в порядке показа при старте (требует хранить порядок показа — правка хранения, kkk.5). Доставка — подтвердить, что нужны отчёты по истёкшей сессии и по сессии без единого ответа: со списками по `question_id` они становятся доставляемыми, сегодня теряются с ошибкой в журнале. | подтверждено владельцем 2026-12-23 | Non-Goals, D5 (пункты 3, 7), «Доменная модель», «Швы для тестов», Risks / Trade-offs |
| З9 | Генераторы в CI | **А** — `protoc` — официальный архив `v29.3` с GitHub Releases, плагины и swag — `go install …@<версия>`; версии в одном месте taskfile и в документации. Новый внешний артефакт в прогоне (риск 504 при загрузке — `study_platform-dro`). Альтернатива: **Б** — пакеты apk внутри сборного образа, версии привязаны к тегу образа, локальная разработка ставит те же. | одобрено владельцем 2026-12-23 | D6, D9 (`AGENTS.md`), Risks / Trade-offs |

**Решения оркестратора в рамках правил владельца** (2026-12-23, после критики раунда 1): исправление ao3 (`study_platform-ao3`) в kkk.3 не входит — конструктор клиента toolkit change не меняет, баг остаётся в эпике `study_platform-50a`; перебор имён по времени signin записан в kkk.4; журнал кода регистрации — баг `study_platform-qey`; `occurred_at` — Open Questions, решение на гейте спеки.

**Утверждение спеки (гейт владельца):** ______

## Decisions

### D1: HTTP envelope и маппинг ошибок — в toolkit

**1. Функция и таблица.** `httpx.Error(w, err)` находит статус ошибки в таблице и пишет тело через `WriteError` — та остаётся единственной функцией записи тела. Middleware на таблицу не переводятся: доменных ошибок у них нет, тело они уже пишут через ту же функцию (`toolkit/pkg/middleware/introspection.go:51,61,64`, `toolkit/pkg/port/http/http_port.go:137,141`).

Таблица — упорядоченный список, а не map: если ошибка совпадает с несколькими строками (`errors.Is` истинен для каждой), ответ определяется первой строкой и не зависит от порядка обхода.

| № | Ошибка | Статус |
|---|---|---|
| 1 | `ErrInvalidParam` | 400 |
| 2 | `ErrUnauthorized` | 401 |
| 3 | `[З1-А]` `ErrInvalidPassword` | 401 |
| 4 | `ErrForbidden` | 403 |
| 5 | `ErrNotFound` | 404 |
| 6 | `ErrAlreadyExists` | 409 |
| 7 | `ErrInvalidState` | 409 |
| 8 | `ErrUnprocessableEntity` | 422 |
| 9 | `ErrServiceUnavailable` (новая sentinel-ошибка, D3) | 503 |
| — | всё прочее: `ErrInternal`, `ErrReportingServiceStopped`, `accessor.ErrAssertion` | 500 |

Против четырёх сегодняшних копий добавляются 409 по `ErrInvalidState`, 422, 503 и 403 в reporting; `accessor.ErrAssertion` в question перестаёт давать 403.

**2. Где живут sentinel-ошибки таблицы `[З4]`.** Toolkit не видит sentinel-ошибки сервисов (Context, «Правила импортов»), поэтому таблицы «напрямую по sentinel-ошибкам сервисов» в toolkit не бывает.

- **Вариант А (рекомендуется; требует одобрения).** Новый пакет `toolkit/pkg/apperr` — словарь из десяти sentinel-ошибок с сегодняшними текстами (одно исправление — ниже): `ErrInvalidParam`, `ErrUnprocessableEntity`, `ErrInvalidPassword`, `ErrUnauthorized`, `ErrForbidden`, `ErrNotFound`, `ErrAlreadyExists`, `ErrInvalidState`, `ErrInternal`, `ErrServiceUnavailable`. `entities/errors.go` сервисов объявляют те же имена как ссылки на него (`var ErrNotFound = apperr.ErrNotFound`), поэтому `errors.Is` в коде и тестах не меняется; сервисные sentinel-ошибки остаются локальными (auth — `ErrInvalidJWT`, reporting — `ErrReportingServiceStopped`). В `toolkit/pkg/middleware` ошибка `ErrUnauthorized` становится ссылкой на словарь: иначе таблице в `httpx` понадобился бы импорт `middleware`, а тот импортирует `httpx` — цикл. Depguard: в список `entities` (`.golangci.yml:36-46`) добавляется `github.com/parta4ok/kvs/toolkit/pkg/apperr`; `cases` словарь не импортирует — команды работают с именами `entities`. Одну таблицу видят все четыре HTTP-порта; клиент gRPC возвращает sentinel-ошибки словаря (D2); sentinel-ошибки kkk.4 подключаются одной строкой.
- **Вариант Б (запасной; без смены правил).** В `httpx` — тип таблицы `StatusMap` (тот же упорядоченный список) и функция `httpx.Error(w, err, m)`. Таблица одна на сервис и собирается в его `pkg/dto` — вместо `error_dto.go`: этот пакет импортируют все четыре портовых пакета (`auth/.../server.go:11`, `question/.../public/server.go:11`, `question/.../private/server.go:10`, `reporting/.../server.go:10`). В таблицу входят sentinel-ошибки сервиса и `middleware.ErrUnauthorized`; `ErrServiceUnavailable` объявляется в `reporting/internal/entities/errors.go`. Сегодня `pkg/dto` не импортирует ни `entities`, ни toolkit — для варианта Б это новый импорт, правилами не запрещённый. Цена: три одинаковые таблицы и перевод sentinel-ошибок в двух gRPC-адаптерах (D2, пункт 4). Тело, функция записи, правило текста и набор статусов не меняются.

**Текст `ErrUnprocessableEntity`.** В question ошибка объявлена с опечаткой — `unprocessible entity` (`question/internal/entities/errors.go:9`; пункт 1 бага `study_platform-e72`). В новый словарь переносится исправленный текст `unprocessable entity`; при `[З4-Б]` исправление живёт в `question/internal/entities/errors.go`. С ним все ответы 422 получают один текст.

**3. Текст `err_msg`.** Для ошибок из таблицы — текст sentinel-ошибки совпавшей строки (значение словаря `[З4-А]` или сервисной sentinel-ошибки `[З4-Б]`), а не `err.Error()`: тексты обёрток клиенту не уходят. Сегодня в 4xx уходит вся цепочка, в 404 question — вместе с текстом драйвера БД (`auth/internal/port/http/public/server.go:763-767`, `question/internal/adapter/storage/postgres/storage.go:368`). Для остальных (500) — константа `internal error` (сегодня — `storage.go:373`). Цепочка остаётся в журнале и спане: обработчик логирует ошибку до вызова `httpx.Error`, как сегодня до `errProcessing`; `httpx` не логирует — у пакета нет зависимости от журнала. Вариант «`err.Error()` для строк таблицы» отвергнут по критике раунда 1: 4xx раскрывал бы внутренние детали, а З1 держался бы на одинаковом тексте обёрток в двух ветках команды.

**4. 422.** Ответ без `question_id`: обработчик перестаёт переоборачивать ошибку `NewUserAnswer` в `ErrInvalidParam` (`question/internal/port/http/public/server.go:286-293`) — sentinel-ошибка `ErrUnprocessableEntity` (`question/internal/entities/user_answer.go:11-13`) доходит до таблицы. Тема без вопросов: в `CreateSession` после `GetQuestions` (`question/internal/cases/session_service_base.go:108-113`) пустой список возвращает `ErrUnprocessableEntity` до `SetQuestions` и `StoreSession`. При нескольких темах 422 возникает, только если вопросов нет ни по одной; частичный набор — как сегодня. Инвариант `SetQuestions` в `InitSessionState` (`question/internal/entities/init_session_state.go:33-35`) остаётся, но из `CreateSession` становится недостижимым.

**5. 409 при повторном завершении.** Нового кода в домене нет: `SetUserAnswer` в `CompletedSessionState` возвращает `ErrInvalidState` до изменения данных (`question/internal/entities/completed_session_state.go:52-54`), проверка владельца идёт раньше (`session_service_base.go:153-164`). Добавляется строка 7 таблицы.

**6. 403 в reporting.** `ErrForbidden` попадает в ответ через таблицу (сегодня ветки нет — `reporting/internal/port/http/public/server.go:114-121`).

**7. Отказ signin `[З1]`.** `[З1-А]`: `SignInCommand` возвращает `ErrInvalidPassword` и для неверного пароля (`auth/internal/cases/command/signin_command.go:67-72`), и для неизвестного пользователя (`:51-57` — вместо пришедшего от хранилища `ErrNotFound`); строка 3 таблицы даёт 401, а тело в обоих случаях одинаково по построению: `err_msg` несёт текст sentinel-ошибки строки (пункт 3), тексты обёрток остаются в журнале и могут различаться. Сваггер уже объявляет 401 (`auth/.../server.go:114`). Ошибка хранилища, отличная от `ErrNotFound`, проходит как раньше — 500. `[З1-Б]`: команда та же, строка 3 даёт 400. `[З1-В]`: команда и таблица не меняются, остаются 404 и 500, строки 3 нет.

**8. Ответы роутера `[З6]`.** `[З6-А]`: при сборке mux в `toolkit/pkg/port/http` (`http_port.go:78-89`) назначаются обработчики `NotFound` (404) и `MethodNotAllowed` (405); тело пишет `httpx.WriteError` с константами `not found` и `method not allowed`. Сборка mux вынесена из `Start` в `handler()` — шов теста («Швы для тестов»). Снятый путь `GET /auth/v1/{user_id}/mentor-groups` получает отсюда JSON-тело. `[З6-Б]`: порт не меняется, фронт получает текст chi по умолчанию — это записано в «Контрактном дифе для фронтенда».

**9. Что удаляется.** Четыре `errProcessing` (Context) и три `error_dto.go`; при `[З4-Б]` файлы замещаются таблицей сервиса.

Альтернативы. (а) Одна таблица в toolkit напрямую по sentinel-ошибкам сервисов — невозможна: `toolkit/` не импортирует `*/internal/entities` (видимость Go), а `entities` не импортирует toolkit (depguard). (б) Ключ таблицы — текст причины (`errors.Cause(err).Error()`; `"not found"` и `"invalid param"` во всех сервисах совпадают) — отвергнута: строковое совпадение ломается молча (пример — опечатка в тексте `question/internal/entities/errors.go:9`) и даёт 500 вместо 422. (в) Метод `HTTPStatus() int` на ошибках — отвергнут: sentinel-ошибки объявлены в `entities`, слой не знает транспорт. (г) Оставить `errProcessing`, заменив запись тела на `WriteError`, — отвергнуто: спека требует единую функцию формирования тела, а таблица осталась бы в четырёх копиях с разными ветками. (д) Перевести middleware на таблицу — отвергнуто: им нечего мапить, правка ради одинакового результата. Рабочий запасной вариант — `[З4-Б]`.

### D2: gRPC — статус-коды, маппинг на клиенте toolkit

**1. Proto.** Несовместимо только удаление `Error` (принято владельцем): имена сообщений по проводам не передаются, номера полей не меняются.

| Было (`api/grpc/v1/auth.proto`) | Стало |
|---|---|
| `message Error` (`:32-34`); поля `error`/`Error` в `LinkedUsersResponse` (`:55`), `GroupResponse` (`:81`), `GroupsResponse` (`:86`), `UserInfoResponse` (`:91`) | удаляются |
| `message LinkedID { string LinkedID }` (`:36-38`) | `GetLinkedUsersRequest { string student_id }` |
| `message MentorID { string MentorID }` (`:40-42`) | `GetMentorGroupsRequest { string mentor_id }` |
| `message UserID { string UserID }` (`:44-46`) | `GetUserByIDRequest { string user_id }` |
| `message GroupID { string GroupID }` (`:48-50`) | `GetGroupTitleByIDRequest { string group_id }` |
| `LinkedUsersResponse.Recipient`, `.Student` (`:53-54`) | `recipient`, `student` |
| `UserInfoResponse.User` (`:90`); `GroupResponse.Group` (`:80`) | `user`; `group` |
| `Student.name` (`:69`) | `[З2-А]` `username`; при `[З2-Б]` не меняется |

Сообщения-запросы не удаляются: RPC требует тип запроса. Именование запросов — по образцу существующего `IntrospectRequest`. Генерация — `task grpc:generate`.

В четырёх сообщениях ответа номер и имя удалённого поля зарезервированы — по два оператора на сообщение, чтобы будущее поле не заняло номер `Error`:

| Сообщение | Зарезервировано |
|---|---|
| `LinkedUsersResponse` (`:55`) | `reserved 3;`, `reserved "error";` |
| `GroupResponse` (`:81`) | `reserved 2;`, `reserved "Error";` |
| `GroupsResponse` (`:86`) | `reserved 2;`, `reserved "error";` |
| `UserInfoResponse` (`:91`) | `reserved 2;`, `reserved "Error";` |

**2. Сервер.** Одна приватная функция в `auth/internal/port/grpc/private/server.go` переводит ошибку команды в статус-код; каждый метод строится одинаково: выполнить команду → при ошибке вернуть `status.Error` → заполнить ответ.

| Ошибка | Код |
|---|---|
| `ErrInvalidParam` | `InvalidArgument` |
| `ErrNotFound` | `NotFound` |
| `ErrInvalidJWT` | `Unauthenticated` |
| всё прочее (`ErrInternal`, ошибки хранилища) | `Internal` |
| `Introspect` дополнительно: `ErrNotFound` (удалённый пользователь) | `Unauthenticated` — как сегодня (`server.go:45-48`) |

Текст статуса — `err.Error()`: транспорт внутренний, по тексту журнал потребителя отличает причины. Ошибки приведения типа результата команды (сегодня завёрнуты в `ErrInvalidJWT` — `server.go:107,:120`) заворачиваются в `ErrInternal` → `Internal`. Ответ с пустыми полями и `nil`-ошибкой не возвращается ни одним методом.

**3. Клиент toolkit** (`toolkit/pkg/auth/client`). Таблица одна для всех пяти методов, включая `Introspect`:

| Код статуса | Ошибка клиента |
|---|---|
| `InvalidArgument` | `ErrInvalidParam` |
| `NotFound` | `ErrNotFound` |
| `Unauthenticated` | `ErrUnauthorized` |
| всё прочее, включая транспортные (`Unavailable`, `DeadlineExceeded`) | `ErrInternal` |

Обёртка — `github.com/pkg/errors`: `errors.Wrapf(<sentinel-ошибка строки>, "<метод>: %v", <статусная ошибка>)`. Sentinel-ошибка стоит в цепочке — `errors.Is` работает через дальнейшие обёртки потребителя; текст статус-кода уходит в сообщение обёртки — по нему журнал потребителя отличает причины (пункт 2). Статусная ошибка gRPC в цепочке не сохраняется: у `pkg/errors` одно звено-cause (`errors.go:163,248`), обёртка держит либо sentinel, либо статус, а потребителя `status.Code` на результате клиента нет — оба адаптера интроспекции переведены на sentinel в той же задаче (пункт 5). Конструктор `New` не меняется (Non-Goals): значения по умолчанию подставляются только при пустом списке опций, поэтому тесты клиента строят его без опций, на loopback-слушателе.

**4. Чьи sentinel-ошибки возвращает клиент `[З4]`.** `[З4-А]`: словаря `apperr`; адаптеры question и reporting работают с именами своего `entities`, которые указывают на те же значения, — перевода нет. `[З4-Б]`: клиент возвращает sentinel-ошибки своего пакета (`client.ErrInvalidParam`, `client.ErrNotFound`, `client.ErrUnauthorized`, `client.ErrInternal`); адаптеры `question/internal/adapter/introspector/auth_service` и `reporting/internal/adapter/auth_service` переводят их в sentinel-ошибки сервиса — пять методов, два пакета. В дельте `AGC` «Клиенты мапят коды в ошибки домена» это записано прямо: `[З4-А]` — ошибки клиента те же значения, что sentinel-ошибки `entities` сервисов-потребителей; при `[З4-Б]` — sentinel-ошибки пакета клиента с переводом в адаптерах.

**5. Адаптеры question и reporting.** Две правки в разных циклах.

- *Цикл A, задача 1.4 — вместе с таблицей клиента.* Ветка интроспекции «отказ аутентификации» (`question/.../auth_service/auth.go:52-56`, `reporting/.../auth_service/auth.go:246-250`) сверяется с sentinel-ошибкой клиента (`errors.Is(err, middleware.ErrUnauthorized)`) вместо `status.Code`. Это одно изменение с двух сторон: после пункта 3 `status.Code` на ошибке клиента даёт `Unknown`, и ветка, оставшаяся на `status.Code`, отдала бы невалидный токен в `ErrInternal` → 500, пока до неё не дошёл бы цикл E. При `[З4-Б]` адаптер сверяется с sentinel-ошибкой пакета клиента и переводит её в `middleware.ErrUnauthorized` здесь же.
- *Цикл E, задача 5.4.* Проверки `Error.message` и nil-guard'ы удаляются (`reporting/internal/adapter/auth_service/auth.go:80-85,:127-138,:181-187,:219-225`). Остаётся одна проверка: `GetLinkedUsers` при статусе OK без `recipient` → `ErrNotFound` — сигнал «нет получателя», cases не меняются (`reporting/internal/cases/reporting_service.go:227-235`). При статусе OK сервер заполняет `student`, `user` и `group` (`auth/internal/port/grpc/private/server.go:144-151,:262-270,:316-320`), геттеры protobuf nil-безопасны. При `[З4-Б]` здесь же — перевод sentinel-ошибок клиента в ошибки сервиса (пункт 4).

**6. Последствия для `GetLinkedUsers`.** Студент без группы или группа без ментора — статус OK с пустым `recipient` → адаптер возвращает `ErrNotFound` → задача завершается без отчёта, как сегодня. Несуществующий студент — статус `NotFound` → клиент → `ErrNotFound` → тот же исход; сегодня `ErrInternal` и ошибка задачи. Сообщение потребитель подтверждает при постановке задачи (`reporting/internal/port/nats/consumer.go:79-81`), поэтому меняется только уровень записи в журнале: Warn вместо Error.

**7. Дельта `report-delivery`.** Требование «Ответ auth без данных не приводит к падению» (`openspec/specs/report-delivery/spec.md:32-44`) переписывается под статус-коды: адаптер переводит `NotFound → ErrNotFound`, `InvalidArgument → ErrInvalidParam`, иное → `ErrInternal`, без паники. Сценарии: «Пользователь не найден» (`GetUserByID` → `NotFound`, задача завершается ошибкой, отчёт не формируется), «Группа не найдена» (`GetGroupTitleByID` → `NotFound`, то же), «Некорректный идентификатор» (`InvalidArgument` → `ErrInvalidParam`, то же), «Студент не найден» (`GetLinkedUsers` → `NotFound`, терминальный исход без отчёта). Требование «Результат сессии без получателя» (`:9-21`) меняется только формулировкой: «пустой `Recipient` в ответе auth» после D2 читается как статус OK с пустым `recipient`; поведение прежнее, неточность формулировки снимается той же дельтой. Оба блока — в `specs/report-delivery/spec.md`.

Альтернативы. (а) Оставить `Error{message}` и разбирать текст — отвергнуто: строковый контракт, потребитель не различает причины (сегодня всё → `ErrInternal`). (б) `status.WithDetails`, богатая модель ошибок — отвергнуто: потребителей вне монорепозитория нет, хватает четырёх кодов. (в) Маппинг в каждом адаптере по `status.Code` (как сегодня в `Introspect`) — отвергнут: одна таблица в двух адаптерах и пяти методах; её место — в клиенте toolkit. (г) Клиент возвращает sentinel-ошибки сервисов-потребителей — невозможно: toolkit их не видит. (д) Удалить сообщения-запросы `LinkedID`, `MentorID`, `UserID`, `GroupID` — невозможно: RPC требует тип запроса; переименовываются поля и сообщения. (е) Тип ошибки, который держит и статус-код, и sentinel (`Is` и `Unwrap` на одном значении), — отвергнут: своя реализация `Is`/`Unwrap` ради потребителя `status.Code`, которого после пункта 5 нет.

### D3: 202 для отчётов и 503 при переполнении очереди

- `GET /reporting/v1/passed-topics` отвечает 202 с пустым телом (сегодня 200 — `reporting/internal/port/http/public/server.go:104`): отчёт асинхронный, 200 с пустым телом не сообщал, что отчёта ещё нет.
- 503: новая sentinel-ошибка `ErrServiceUnavailable`; ветка `default` добавляется только в `select` метода `GetPassedTopicsByGroups` (`reporting/internal/cases/reporting_service.go:202-209`) — очередь задач заполнена, метод сразу возвращает `ErrServiceUnavailable`, HTTP-путь даёт 503. `DeliverySessionResult` остаётся блокирующим.
- 403 на маршруте — через таблицу D1.

Альтернативы. (а) 202 с идентификатором задачи в теле — отвергнуто: требования нет, способа узнать статус задачи тоже. (б) 503 после таймаута ожидания слота — отвергнуто: фиксированное ожидание ради отказа, который можно дать сразу. (в) `default` в обоих методах, включая NATS-потребителя, — отвергнуто: для потребителя блокировка — противодавление, а `Nak` без задержки при `MaxDeliver = -1` (`toolkit/nats/migrations/cmd/main.go:150,176`) дал бы горячий цикл досдач. (г) 429 вместо 503 — отвергнуто: 429 описывает лимит клиента, здесь перегрузка сервиса.

### D4: `mentor-groups` по субъекту токена

- Маршрут — `basePath + getMentorGroupsPath` (`auth/internal/port/http/public/server.go:88`), право `mentor` остаётся.
- Обработчик: ментор — субъект токена (`accessor.Subject(ctx)`, уже читается — `:539`); удаляются проверка пустого `user_id` (`:530-536`) и сравнение с субъектом (`:540-547`); отсутствие claims в контексте → `ErrForbidden` — как сегодня, где отсутствие субъекта считалось несовпадением.
- Снятый путь `GET /auth/v1/{user_id}/mentor-groups`: `[З6-А]` 404 с телом envelope от роутера; `[З6-Б]` 404 с текстом chi.
- Требование «Владелец запроса групп ментора» снимается (уже в дельте `auth-http-access`); L2-тест его сценария удаляется (`test/l2/auth_l2_test.go:140-169`).

Альтернативы. (а) Оставить путь с `{user_id}` и проверку принадлежности — отвергнуто: принцип ownership един для сервисов (субъект из токена, путь без идентификатора владельца — так же в question). (б) Брать ментора из параметра запроса — то же: идентификатор владельца снова приходит от клиента.

### D5: События — версионированный контракт в `toolkit/pkg/events/v1`

**1. Пакет и конверт.** Новый пакет `toolkit/pkg/events/v1`: stdlib и `github.com/pkg/errors`, без NATS-клиента. Типы событий, конверт и функции кодирования — единственное место, где описан межсервисный контракт; сервисы хранят доменные типы, преобразование домен ↔ контракт — в адаптерах и портах.

```go
const Version = "1"

type Envelope struct {
	EventType  string          `json:"event_type"`
	Version    string          `json:"version"`
	OccurredAt time.Time       `json:"occurred_at"` // RFC 3339
	Payload    json.RawMessage `json:"payload"`
}

func NewEnvelope(eventType string, occurredAt time.Time, payload any) (Envelope, error)
func Marshal(env Envelope) ([]byte, error)
func Unmarshal(data []byte) (Envelope, error)
func (env Envelope) SessionCompleted() (*SessionCompleted, error)
func (env Envelope) ReportReady() (*ReportReady, error)
func (env Envelope) DynamicRegistrationStarted() (*DynamicRegistrationStarted, error)
```

- `NewEnvelope` проставляет `Version` и кодирует полезную нагрузку: версия в одном месте, производитель задаёт тип и время. `Marshal` отдаёт байты сообщения; `Unmarshal` читает конверт; типизированные методы проверяют `event_type` и декодируют полезную нагрузку в тип.
- Проверки в пакете — только структурные, по контракту. Ошибки пакета: `ErrMalformed` (не JSON; отсутствует обязательное поле конверта — `event_type`, `occurred_at`, `payload`; `occurred_at` не RFC 3339; полезная нагрузка не декодируется в тип; значение вне перечисления), `ErrUnsupportedVersion` (`version != "1"`, включая отсутствующее поле — пустую строку), `ErrEventTypeMismatch` (тип не соответствует методу). Порядок в `Unmarshal` фиксирован: разбор JSON → версия → обязательные поля → формат `occurred_at`. Версия проверяется первой после разбора JSON, до проверок обязательных полей, и в набор `ErrMalformed` не входит: строка старого формата без `version` получает `ErrUnsupportedVersion` (подтверждение с предупреждением у потребителя), а не `ErrMalformed`. Бизнес-правила (ответ ссылается на вопрос сессии, порог сдачи) остаются в доменах сервисов.

**2. Типы полезной нагрузки.**

| Тип | Поля JSON | Субъект |
|---|---|---|
| `SessionCompleted` | `user_id`, `topics`, `questions[]{question_id, subject, variants}`, `answers[]{question_id, selections}`, `status`, `score` | `sessions.result` |
| `ReportReady` | `kind` (`session_result` \| `passed_topics`), `format` (`html`), `content` (UTF-8 строка), `recipient{id, contacts}` | `report.<kind>` |
| `DynamicRegistrationStarted` | `content` (UTF-8 строка), `recipient{id, contacts}` | `report.short_password` |

Константы `event_type` и субъектов живут в том же пакете; имя события в конверте — `SessionCompleted`, `ReportReady`, `DynamicRegistrationStarted`. `question_id` — строка, как в HTTP DTO question и в домене (`Question.ID() string`, `UserAnswer.questionID string`). По проводам меняется против сегодняшнего DTO (`toolkit/pkg/broker/nats/dto.go:22-47`): `payload []byte` (base64) → `content`-строка; ключ `recipient.Name` исчезает (`id`, `contacts`); появляется `version` и `occurred_at`.

**3. Смысл полей `SessionCompleted`.** `questions` — все вопросы сессии; `answers` — как отправил пользователь, часть вопросов может остаться без ответа. `status`: `expired`, иначе `passed` при `score ≥ 60`, иначе `failed`. `score` — доля верных ответов × 100 без округления; знаменатель — число вопросов сессии, как сегодня (`question/internal/entities/completed_session_state.go:80`); для `expired` — 0.

Порядок списков `[З8]`. Сегодня порядка нет: вопросы держатся map'ом (`completed_session_state.go:20`). `[З8-А]`: оба списка сортируются по возрастанию числового `question_id` — совпадает с порядком загрузки из БД (`storage.go:512-513`), идентификаторы приходят из `BIGINT` (`storage.go:555`). `[З8-Б]`: `answers` — в порядке отправки, `questions` — в том же порядке, вопросы без ответа — в конце. `[З8-В]`: отложено до kkk.5, до тех пор как А.

**4. Домен question.** `entities.SessionResult` теряет `IsSuccess`, `IsExpire`, `Grade` (`question/internal/entities/session.go:82-90`) и получает `Status` (перечисление `passed | failed | expired`), `Score float64` и списки `Questions{QuestionID, Subject, Variants}`, `Answers{QuestionID, Selections}`.

- Инварианты: `expired` влечёт `Score = 0`; иначе `passed` тогда и только тогда, когда `Score ≥ DefaultBorderResult` (`completed_session_state.go:16`); список `Questions` содержит все вопросы сессии; ответ с `question_id` вне вопросов сессии — `ErrInvalidParam` (как сегодня, `:66-71`); списки заполняются и для истёкшей сессии (сегодня пустые — `:57-62`).
- Хранение не меняется: запись `StoreSession` заполняет прежние колонки из нового результата — `is_passed = (status == passed)`, `comment` — прежняя строка (`storage.go:286-287`); колонку `comment` никто не читает (`storage.go:719-726` — сканируется и не используется). Текст для `comment` и для HTTP-поля `grade` вычисляет один метод домена в сегодняшнем формате (`"%.2f percents"`, `"session expired"` — `completed_session_state.go:76,84`), его используют адаптер хранилища и HTTP-порт. Колонки `status`/`score` и порог из конфига — kkk.5.

Форма результата в HTTP `[З3]`. Обе HTTP-точки берут результат из домена (`question/internal/port/http/public/server.go:316-317` и `:494-498`); восстановление завершённой сессии пересобирает состояние из вопросов и ответов (`storage.go:735-779`). `[З3-А]`: публичный ответ прежний — `is_success = (status == passed)`, `grade` — тот же текст; для фронта ничего не меняется. `[З3-Б]`: в `question-http-access` требование «Форма результата сессии в HTTP» меняется — HTTP отдаёт `status` и `score`, метод домена остаётся только у хранилища до kkk.5. Публичный ответ `/completed_sessions` при `[З3-А]` не меняется: это зафиксировано требованием `QHA` «Форма результата сессии в HTTP», регрессионный тест вносит тестировщик в задаче 6.1.

**5. Outbox.** Конверт собирает адаптер хранилища при завершении сессии (`storage.go:894-938`): `NewEnvelope(SessionCompletedEventType, now, payload)` → `Marshal` → `kvs.outbox.payload`. Строка outbox остаётся готовым сообщением. Метка в колонке `kvs.outbox.type` не меняется — `SessionResultEvent` (`storage.go:933`, `question/internal/entities/event/session_complete_event.go:9`): `GetUnpublishedEvents` падает целиком на неизвестной метке (`storage.go:977-992`), а flush удаляет только опубликованные строки (`storage.go:1071-1073`) — переименование метки вместе с `event_type` заблокировало бы публикацию всех строк после релиза, если бы в outbox осталась старая. Метка внутренняя, с типом события в конверте она не связана.

Строки, записанные до релиза, не имеют `version` → у потребителя `ErrUnsupportedVersion` → подтверждение и предупреждение (сценарий «Строка outbox без версии» в `EC` «Единый версионированный контракт»). Их отчёты теряются; условие выкладки — в Migration Plan.

**6. Субъект отчёта по сессии** — `report.session_result` вместо `report.session_result_<ФИО студента>` (`reporting/internal/entities/session_result.go:90-101`): субъект не содержит персональных данных, hub различает отчёты полем `kind`, а не суффиксом субъекта. Стрим `report.>` и фильтр потребителя покрывают оба субъекта (`toolkit/nats/migrations/cmd/main.go:156-165`) — миграции стримов нет.

**7. reporting.** Consumer декодирует конверт методом `SessionCompleted()` и строит `entities.SessionResult` со списками. Валидация ослабляется: `answers` может быть пустым, `questions` — нет (сегодня пустые карты отклоняются — `reporting/internal/entities/session_result.go:53-59`). HTML строится по списку `Questions` в порядке события, ответ ищется по `question_id`; отсутствует — «Ответ не дан» (шаблон уже умеет — `session_result_to_html_strategy.go:463-469`); статус («Успех», «Неудача», «Время истекло»), цвет и строка резюме выводятся из `Status`/`Score`. Publisher кодирует `ReportReady` (`kind`, `format: html`, `content` — готовый HTML, `recipient`) и публикует на `report.<kind>`.

Доменный `Kind()` остаётся `report.<kind>`. `SetMessageType()` у `SessionResult` ставит `report.session_result` (`ReportType` + `SessionResultType`; сегодня — с суффиксом ФИО, `reporting/internal/entities/session_result.go:90-96`), у `PassedTopicsReport` — `report.passed_topics`, как сегодня (`passed_topics_report.go:90-92`); в cases он вызывается перед `ConvertToFormat` (`reporting/internal/cases/reporting_service.go:293`). Стратегии HTML выбираются по подстрокам `Kind()` — `report` и `session_result` / `passed_topics` (`session_result_to_html_strategy.go:19-25`, `passed_topics_to_html_strategy.go:18-23`): выравнивать `Kind()` по контрактному `kind` без префикса нельзя — стратегия перестанет применяться, и каждый отчёт получит «strategy not set» (`representer.go:36-38`). Контрактный `kind` (`session_result`, `passed_topics`) выводит publisher — срезает префикс `report.` с `event.Kind()`.

Два новых случая доставки `[З8]`. Со списками отчёты, которые сегодня теряются с ошибкой в журнале, становятся доставляемыми: по истёкшей сессии и по сессии без единого ответа. При отказе пункт 7 сохраняет сегодняшнее отклонение пустых `answers` (ошибка задачи), остальное не меняется.

**8. notificationhub.** `NormalEvent` по форме не меняется: `payload []byte`, `Kind()`, `Format()`, `GetRecipient()` (`notificationhub/internal/entities/normal_event.go:13-18,53-64`). Спека задаёт провод (`content` — строка), а не домен hub, и reporting полезную нагрузку строкой не делает (пункт 7): consumer преобразует `content` в байты (`[]byte(content)`); тип полезной нагрузки в домене и нотификаторах не меняется. `entities` hub не импортирует `events/v1`: depguard для `entities` пропускает только `apperr` (Context, «Правила импортов»). Поэтому проверка `kind` остаётся в `NewNormalEvent` по локальным константам (`notificationhub/internal/entities/message.go:3-7`) — вместо префиксов (`normal_event.go:26-28`), а значения констант отчётов становятся равны контрактным `kind`. Consumer декодирует по `event_type`: `ReportReady` → `kind` и `format` из события; `DynamicRegistrationStarted` → `report.short_password`, `text` — как сегодня, поведение уведомления о регистрации не меняется (kkk.10).

| Событие | `kind` в hub | `format` | Имя вложения |
|---|---|---|---|
| `ReportReady`, `kind = session_result` | `session_result` (`ReportFinishedSession`) | `html` | `session_result.html` |
| `ReportReady`, `kind = passed_topics` | `passed_topics` (`ReportPassedTopics`) | `html` | `passed_topics.html` |
| `DynamicRegistrationStarted` | `report.short_password` (`ReportShortPassword`) | `text` | `report.short_password.text` |

Имя вложения считает один метод домена — `NormalEvent.FileName()`, `<kind>.<format>` (в интерфейсе `Event`, `message.go:12-17`); его вызывают оба нотификатора вместо `fmt.Sprintf` (`notificationhub/internal/adapter/notifier/mail/base/notifier.go:163`, `.../telegram/notifier.go:72`). У отчётов имя меняется (сегодня `report.<…>.html`), у кода регистрации остаётся прежним: `report.short_password` — и субъект, и тип уведомления.

Граница с kkk.6 `[З5]`. `[З5-А]`: `contacts` передаётся как хранится в auth — `entities.NewUser` hub не меняется; `Content-Type` вложения остаётся `application/octet-stream` (`base/notifier.go:165`); нормализацию ключей, MIME-тип и тему письма делает kkk.6. До этого тема письма — значение `kind` (`session_result`, `passed_topics`), потому что тема ставится из `Kind()` (`base/notifier.go:144`). Поле `title` появится в `ReportReady` аддитивно, без смены версии: незнакомое поле потребитель игнорирует. `[З5-Б]`: нормализация ключей переносится к производителям (auth — контакты пользователя, reporting — contacts получателя), `Content-Type` — `text/html`.

**9. auth.** Publisher кодирует `DynamicRegistrationStarted{content, recipient}` вместо `DynamicRegistrationEventDTO` (`auth/internal/adapter/message_broker/nats/publisher.go:37-54`); `content` — тот же четырёхзначный код строкой, субъект `report.short_password`.

**10. Удаление дублей.** Живой общий DTO и четыре мёртвых файла удаляются; после цикла F поиск по `.go`-коду пуст в следующих областях.

| Что | Где пусто | Что остаётся по решению |
|---|---|---|
| `toolkit/pkg/broker/nats/dto.go` | файл отсутствует; импорт `github.com/parta4ok/kvs/toolkit/pkg/broker/nats` без суффикса `/publisher` не встречается в `.go`-коде. Каталог остаётся из-за подкаталога `publisher`, пакет в нём исчезает | импорты `toolkit/pkg/broker/nats/publisher` |
| `question/pkg/dto/broker_message.go` (`SessionResultPayloadDTO`, `EventDTO`) | файл отсутствует | HTTP-типы с похожими именами: `dto.SessionResultDTO` (`question/pkg/dto/session_dto.go`), `dto.UserDTO` (`auth/pkg/dto/user_dto.go`) |
| `reporting/pkg/dto/session_result_dto.go` (`SessionResultDTO`, `EventDTO`), `reporting/pkg/dto/report_event_dto.go` (пустой), `notificationhub/pkg/dto/event_dto.go` (`EventDTO`, `UserDTO`) | файлы отсутствуют; каталог `notificationhub/pkg/dto` удаляется целиком | — |
| константы `SessionResultEvent` в потребителях | декларации `reporting/internal/port/nats/consumer.go:18` и `notificationhub/internal/port/nats/consumer.go:17` удаляются | `SessionCompleteEventType` со значением `SessionResultEvent` в question — метка outbox (пункт 5) |

**11. Границы с соседними changes.** kkk.5 (Non-Goals): хранение и порог; его полезная нагрузка — `events/v1.SessionCompleted` («зависит от `unify-contracts`», `question-session-domain/design.md`, D6). kkk.6: `title`, нормализация ключей, MIME-тип, ack/nak в toolkit — здесь меняется только декодирование.

Альтернативы. (а) Оставить map с текстовым ключом — отвергнуто: коллизии одинаковых текстов и случайный порядок. (б) Ключ `question_id`, структура map — отвергнуто: порядок не сохраняется, а отчёту нужен определённый. (в) Конверт без `event_type` — отвергнут: потребитель не различает типы до декодирования; сегодня эту роль частично играл субъект. (г) Версия в субъекте (`sessions.result.v1`) — отвергнута: смена версии потребовала бы миграции стримов и потребителей, а поле `version` читается до декодирования. (д) protobuf для событий — отвергнут: второй формат контракта и генератор ради внутреннего JSON с несколькими потребителями. (е) Доменный `SessionResult` равен типу контракта — невозможен: depguard запрещает `entities` импортировать toolkit. (ж) Хранить в outbox полезную нагрузку без конверта и собирать конверт при публикации — отвергнуто: `event_type` и `occurred_at` известны в момент завершения, строка outbox становится готовым сообщением. (з) Перевести хранение на `status`/`score` сейчас — отвергнуто: миграция и восстановление результата — kkk.5. (и) Проверять `kind` в hub по перечислению контракта — невозможно: `entities` hub не импортирует `events/v1` (depguard); (к) `NormalEvent` с полезной нагрузкой строкой — отвергнуто: спека задаёт провод, а не домен hub; преобразование в consumer не трогает нотификаторы.

### D6: Drift-check генерируемых контрактов в CI `[З9]`

**Job `contracts`** (`.github/workflows/ci.yml`) — отдельный job до сборки образов; остальные job генераторы не устанавливают.

1. Checkout, Go и Task, кэш модулей Go — как в `setup-and-lint`, но без действия `setup-environment`: оно требует секреты `mail-password` и `tg-bot-token` и пишет `.env` (`.github/actions/setup-environment/action.yml:8-13,17-24`), а генераторам нужны только Go и Task. Go ставится шагом `actions/setup-go@v5` с той же версией, что в действии (`:26-29`), Task — той же командой (`:31-33`); секреты в job не передаются.
2. `task contracts:tools` — установка генераторов с закреплёнными версиями. Версии объявляются один раз, в переменных `taskfile.yml` (`vars:`), и больше нигде: `protoc` 29.3, `protoc-gen-go` v1.36.6, `protoc-gen-go-grpc` v1.5.1, `swag` v1.16.4 — те, которыми сделаны коммитнутые генераты (Context, «Генераторы»). `[З9-А]`: `protoc` — официальный архив `v29.3` с GitHub Releases (релиз опубликован 2025-01-08; есть `protoc-29.3-linux-x86_64.zip` для CI и `protoc-29.3-osx-aarch_64.zip`, `protoc-29.3-osx-x86_64.zip` для локальной разработки), плагины и swag — `go install …@<версия>`. `[З9-Б]`: пакеты apk в сборном образе, версии привязаны к тегу образа, локальная разработка ставит те же версии вручную.
3. `task contracts:check` — `task grpc:generate`, `task swag_gen`, затем `test -z "$(git status --porcelain -- api/)"`: список изменений в `api/` пуст. Форма вместо `git diff --exit-code`: diff не видит новых неотслеженных файлов.
4. `build-services` получает `needs: contracts`: образы собираются из коммитнутых генератов (`dockerfile:12,19,23,27,31`), поэтому проверка идёт до сборки — иначе образ соберёт устаревшие генераты, а сбой найдётся в L2.

Локально разработчик выполняет те же две задачи; последовательность для CI и для машины одна. Го-тест `TestSwagGenTasksReproduceCommittedSpecs` остаётся быстрой локальной охраной там, где swag установлен; для proto проверки тестом нет — истиной для обоих генераторов является job.

Ограничители `test/ci` соблюдены: job не вызывает `setup-environment`, поэтому `.env` в нём не создаётся (счётчик мест в `ci.yml` остаётся равным одному — `test/ci/env_export_test.go:31-32`); в тексте `run:` нет выражений `${{ … }}` — версии приходят из taskfile (`test/ci/env_secret_test.go:225-234`).

Альтернативы. (а) Дрейф проверяет Go-тест, вызывающий `protoc` и `swag`, — отвергнуто: тест зависит от инструментов в `PATH` и пропускается там, где их нет (`question/internal/port/http/tests/swagger_contract_test.go:150-154`), а в CI их нет. (б) Установка инструментов в каждом job — отвергнуто: четыре копии; один job и `needs`. (в) Проверять после `build-services` — отвергнуто: сбой найдётся позже и дороже. (г) `git diff --exit-code` — заменено (пункт 3). (д) `swag@latest` и `protoc` из apt — отвергнуто: выход зависит от версии (заголовок `protoc` в `.pb.go`, `api/grpc/v1/auth.pb.go:2-4`), проверка невоспроизводима. (е) buf вместо protoc — отвергнут: новый инструмент ради той же генерации. (ж) Вызывать `setup-environment` и в `contracts` — отвергнуто: job получит секреты и `.env`, которые ему не нужны; делать входы действия необязательными — правка действия ради одного job.

### D7: Именование DTO

| Было | Стало | Где |
|---|---|---|
| `login` | `username` | `SigninRequestDTO` (`auth/pkg/dto/signin_dto.go:4`); Go-поле и вызов команды (`auth/internal/port/http/public/server.go:137`) |
| `name` (имя пользователя) | `username` | `AddUserDTO` (`auth/pkg/dto/add_user.go:5`), `UpdateUserDTO` (`update_user.go:4`), `UserDTO` (`user_dto.go:6`) |
| `[З2-А]` `students[].name` | `username` | `StudentDTO` (`auth/pkg/dto/group_dto.go:5`) — ответы `GET /auth/v1/groups` и `GET /auth/v1/mentor-groups`; это имя пользователя (колонка `auth.users.name`, `auth/internal/adapter/storage/postgres/storage.go:89,641`). В proto `Student.name` → `username` (D2) |
| `[З2-А]` `linked_id` | `mentor_id` | `AddGroupRequestDTO` (`auth/pkg/dto/add_group.go:7`), `GroupDTO` (`group_dto.go:12`) — идентификатор ментора, который в gRPC уже назван `mentor_id` |
| `students_ids` | `student_ids` | `StudentsIDsDTO` (`question/pkg/dto/student_dto.go:8`), `StudentsIDs` (`toolkit/pkg/question/client/client.go:47-49`) — внутренний HTTP question ↔ reporting, меняется с двух сторон; требование — `QHA` «Идентификаторы студентов в запросе пройденных тем» |

- `[З2-Б]`: две строки с пометкой `[З2-А]` не выполняются; у фронта одно и то же понятие называется по-разному до отдельного breaking-релиза.
- Не переименовываются: `fullname` (неоднозначности нет), название группы (`GroupDTO.Name`), поле `id` в теле `dynamic-registration` (kkk.10).
- Signin отвечает 200 вместо 201 (`auth/.../server.go:173`): ресурс не создаётся.

**Старые поля в запросе `[З7]`.** `[З7-А]`: стандартный декодер неизвестные поля игнорирует; поведение фиксируется в спеке точно: запрос только со старым полем на `signin` и `add-user` даёт 400 (обязательное поле не заполнено), на `update-user`, где всё необязательно, — 200 без изменений. `[З7-Б]`: декодер с `DisallowUnknownFields` в трёх обработчиках — 400 на любом незнакомом поле у всех клиентов.

### D8: Swagger — аннотации, область разбора, воспроизводимость

**1. Модель envelope в спецификациях.** Аннотации `@Failure` ссылаются на тип toolkit `httpx.ErrorResponse` — на сам envelope, а не на копию; сервисные `ErrorDTO` удаляются (D1). Ключ определения в спецификациях — `httpx.ErrorResponse` (сегодня `dto.ErrorDTO`).

**2. Область разбора — `--dir`.** С текущими флагами задач тип из toolkit не виден (Context). Задачи `swag_gen_*` запускаются из корня репозитория, без `cd`:

```
swag init -g ./internal/port/http/public/doc.go --dir ./<сервис>,./toolkit/pkg/httpx --output ./internal/port/http/public/ --outputTypes json --parseDependency=false --parseInternal=false --exclude <пути от корня>
```

`-g` относится к первому каталогу `--dir` и не меняется. `--exclude` сравнивается с путём обхода точно (swag v1.16.4, `parser.go:1886-1899`), поэтому пути становятся относительно корня и с тем же префиксом `./`, что и `--dir`: `./question/internal/port/http/private`, `./question/internal/port/http/public`, `./auth/internal/adapter`. Последующие `mkdir` и `mv` задач уже относительны корня. Вид строки в taskfile сохраняется: `--output <каталог>` двумя словами — так её читает помощник теста.

**3. Результат эксперимента** (копия репозитория вне рабочего дерева, swag v1.16.4; проверено):

| Шаг | Результат |
|---|---|
| Контроль: текущие команды задач на текущих источниках | все четыре коммитнутые спецификации воспроизводятся байт-в-байт, два прогона — включая auth и reporting, которых нет в `TestSwagGenTasksReproduceCommittedSpecs` |
| Форма пункта 2 на тех же источниках | выход байт-в-байт равен коммитнутому у всех четырёх спецификаций, два прогона: смена каталога запуска сама по себе ничего не меняет |
| Состояние после change в копии: 52 аннотации `@Failure` → `httpx.ErrorResponse`, обработчики импортируют `toolkit/pkg/httpx`, три `error_dto.go` удалены | все четыре спецификации генерируются; в `definitions` — `httpx.ErrorResponse` с полями `status_code`, `err_msg`, на него ссылаются все `@Failure`; выход байт-в-байт совпадает между прогонами; JSON отличается от коммитнутого только определением ошибки. Маршруты не расширились: public не содержит `/passed_topics`, private содержит только его |
| Отрицательный контроль: те же источники, текущые флаги | swag падает в каждой из четырёх спецификаций: `cannot find type definition: httpx.ErrorResponse` |
| Атрибут `swagger:model` на типе toolkit | на выход не влияет (хэши совпали) — не требуется |
| Эквивалентная форма: `cd <сервис>` и `--dir .,../toolkit/pkg/httpx` | те же хэши у всех четырёх спецификаций |

Принята форма из корня: пути во всех задачах относительны корня, как у `grpc:generate`. Комментарий над полем типа попадает в `description` свойства — косметика, решается при реализации.

**4. Аннотации auth.** Все девять `@Router` — без префикса `/auth/v1` (`@Router /signin [post]`), как в question. Иначе одно правило «спецификация = `Routes()`» на четыре спецификации не написать, а путь в UI удваивается.

**5. Коды в аннотациях — только достижимые** (по таблице D1 и маршрутам). Набор меняется у пяти операций:

| Операция | Коды |
|---|---|
| `POST /signin` | 200, 400, `[З1-А]` 401, 500 (сегодня объявлены 201, 400, 401, 500) |
| `GET /mentor-groups` | 200, 401, 403, 500 (снимается 400 — параметра пути больше нет) |
| `POST /{session_id}/complete_session` | 200, 400, 401, 403, 404, 409, 422, 500 |
| `POST /start_session` | 201, 400, 401, 403, 404, 422, 500 |
| `GET /passed-topics` | 202, 401, 403, 503, 500 |

В остальных операциях набор не меняется; у операций question и reporting добавляется 401 от middleware, который сегодня не объявлен (кроме приватного порта question — на нём middleware нет). 500 остаётся объявленным у всех операций: любая из них отвечает им при сбое хранилища (сценарий «Хранилище недоступно»).

**6. Тесты контракта** (правит тестировщик — «Швы для тестов»). `TestSwagGenTasksReproduceCommittedSpecs` запускает swag из корня и охватывает четыре задачи. Равенство «спецификация = `Routes()`» распространяется на auth и reporting — оно возможно только после пункта 4.

Альтернативы. (а) Doc-only тип ошибки в каждом `pkg/dto` для аннотаций — не понадобился: с ним формулировку спеки «сервисы SHALL НЕ определять собственные DTO ошибок» пришлось бы сузить до тела ответа. Остаётся запасным на случай, если форма `--dir` в CI поведёт себя иначе, чем локально (версия swag та же). (б) `--parseDependency` вместо `--dir` — тип находится, но swag переименовывает все определения сервиса по полному пути импорта (`dto.AddUserDTO` → `github_com_parta4ok_kvs_auth_pkg_dto.AddUserDTO`), то есть меняются все `$ref` спецификации; на спецификации auth ≈330 мс против ≈40 мс. Отвергнуто.

### D9: Документация и ADR

| Файл | Что меняется |
|---|---|
| `AGENTS.md` | Definition of Done — job `contracts` и его локальный прогон (`task contracts:tools`, `task contracts:check`); генераторы ставятся закреплёнными версиями из taskfile. `[З4-А]` — правило импортов получает исключение: словарь ошибок `toolkit/pkg/apperr` сквозной, как трассировка |
| `docs/auth/docs.md` | signin: `{username, password}` вместо `{login, …}` (`:253`); ответ входа — `200 OK {token}` вместо `201 Created {token}` (`:280`); `GET /auth/v1/mentor-groups` без `{user_id}` и без проверки совпадения с субъектом (`:505`); `add-group` с `mentor_id` вместо `linked_id` (`:435`) `[З2-А]`; `GetLinkedUsers` — отказ статус-кодом, без поля `Error` (`:509`) |
| `question/docs/API.md` | тело ошибки `{"status_code","err_msg"}` вместо `error_message` (`:187-188`, `:244-245`); ссылка на спецификацию (`:281`) → `../api/http/v1/question/public/swagger.json` — та же битая ссылка, что `question/docs/README.md:17` |
| `docs/question/docs.md` | структура `SessionResult` домена: `Status`, `Score`, списки (`:272-276`) |
| `question/docs/swagger.json`, `auth/docs/swagger.json` | удаляются — устаревшие копии со старыми путями (в `auth/docs/swagger.json` есть `/auth/v1/{user_id}/mentor-groups` и `linked_id`, нет `users`, `groups`, `dynamic-registration`); ссылка `question/docs/README.md:17` (ведёт на несуществующий `../api/http/public/swagger.json`) заменяется на `api/http/v1/question/public/swagger.json` |
| `question/docs/DEVELOPMENT.md`, `question/docs/DEPLOYMENT.md` | `swag@latest` (`:22` и `:25`) заменяется установкой закреплённой версии; установка `protoc` и обоих плагинов — `task contracts:tools` |
| `docs/adr/service-health.md` | `:147` — будущее время заменяется настоящим: тела порта состояния остаются вне единого envelope |
| `docs/adr/shared-error-dictionary.md` (новый) | `[З4-А]`: контекст, решение, последствия |
| `docs/adr/event-contract.md` (новый) | D5: версионированный конверт, где живут типы событий, как менять контракт — смену проходят все участники одним релизом при пустых outbox и стримах (Migration Plan) |
| `docs/adr/contract-drift-check.md` (новый) | D6: воспроизводимая генерация, закреплённые версии, проверка до сборки |

Три ADR — решения уровня системы, которым обязаны следовать новые сервисы и changes (словарь ошибок — только при `[З4-А]`). ADR контракта событий добавлен к двум названным в исследовании (словарь ошибок, drift-check): на это решение опирается kkk.5; правила depguard и порядок установки инструментов дублируются в `AGENTS.md`, в ADR — причина решения и последствия. Каталог `docs/adr` существует (`service-health.md`).

Перекрёстные ссылки на соседние changes (правки в них — вне этого change):

- `question-session-domain/tasks.md:14` (задача 2.2) — пометка «частично сделано kkk.3»: `Status`, `Score` и списки уже в домене.
- `reporting-notification-resilience/design.md:31-37`, `tasks.md:22,29` — поле `title`, MIME-тип и нормализация ключей строятся на форме D5; ассерт 202 в задаче 4.2 остаётся как регрессия.
- `complete-authorization/tasks.md:20,23` — новая sentinel-ошибка записывается как `ErrUnprocessableEntity` (сейчас с опечаткой); при `[З4-А]` она и `ErrLastAdmin` подключаются строкой словаря и таблицы, при `[З4-Б]` — строками трёх таблиц.

## Контрактный диф для фронтенда

Раздел передаётся фронтенду как есть. `[Зn]` — строка зависит от решения владельца («Решения владельца»): после ответа пометка снимается, строка приводится к выбранному варианту.

### Изменяется

| Метод и путь | Было | Станет |
|---|---|---|
| `POST /auth/v1/signin` — запрос | `{"login": "…", "password": "…"}` | `{"username": "…", "password": "…"}` |
| `POST /auth/v1/signin` — успех | 201, тело `{"token": "…"}` | 200, тело то же |
| `POST /auth/v1/signin` — отказ | неизвестный пользователь — 404, неверный пароль — 500 | `[З1-А]` 401 в обоих случаях, тело одинаковое; `[З1-Б]` 400 в обоих случаях; `[З1-В]` как было |
| `PUT /auth/v1/add-user` — запрос | `"name"` | `"username"` |
| `PATCH /auth/v1/update-user/{user_id}` — запрос | `"name"` (необязательное) | `"username"` (необязательное) |
| `GET /auth/v1/users` — элементы | `"id"`, `"name"`, `"fullname"`, `"rights"`, `"contacts"`, `"group_id"` | `"name"` → `"username"`, остальное то же |
| `GET /auth/v1/groups`, `GET /auth/v1/mentor-groups` — `students[]` | `"name"` | `[З2-А]` `"username"`; `[З2-Б]` как было |
| `PUT /auth/v1/add-group` — запрос; `GET /auth/v1/groups` — ответ | `"linked_id"` | `[З2-А]` `"mentor_id"`; `[З2-Б]` как было |
| Группы ментора | `GET /auth/v1/{user_id}/mentor-groups`; 403, если `user_id` ≠ субъекту токена | `GET /auth/v1/mentor-groups` — группы владельца токена; 403 только без права `mentor`. Старый путь → 404: `[З6-А]` тело `{"status_code": 404, "err_msg": "not found"}`; `[З6-Б]` текст `404 page not found` |
| `POST /kvs/v1/{session_id}/complete_session` — сессия уже завершена | 500 | 409, данные сессии не меняются |
| `POST /kvs/v1/{session_id}/complete_session` — элемент `user_answers` без `question_id` | 400 | 422, сессия остаётся активной |
| `POST /kvs/v1/start_session` — по теме нет вопросов | 400 | 422 |
| `GET /reporting/v1/passed-topics` | 200, пустое тело | 202, пустое тело; 503, если очередь отчётов заполнена (повторить позже) |
| Тело ошибки от обработчика — auth, question, reporting | `{"status_code": N, "error_message": "…"}`; ключ мог отсутствовать; текст — вся цепочка обёрток | `{"status_code": N, "err_msg": "…"}`; ключ всегда есть; для 4xx текст — текст доменной ошибки без внутреннего контекста, для 500 — `internal error`. Ошибки от проверки токена и прав уже шли в этой форме |
| Неизвестный путь; неверный метод — все публичные HTTP-порты | текст `404 page not found`; 405 с пустым телом | `[З6-А]` 404 и 405 с телом `{"status_code": N, "err_msg": "…"}`; `[З6-Б]` как было |
| Результат сессии (`is_success`, `grade` в `complete_session` и `completed_sessions`) | строки `"75.00 percents"`, `"session expired"` | `[З3-А]` не меняется; `[З3-Б]` поля `status` и `score` — отдельное требование |
| Старые поля `login`/`name` в запросе | — | `[З7-А]` игнорируются (D7); `[З7-Б]` 400 на любом незнакомом поле |

### Не меняется

`DELETE /auth/v1/delete-user/{user_id}` (204); `PUT /auth/v1/add-group` (201, `{"group_id"}`); `POST /auth/v1/dynamic-registration` (200); `GET /kvs/v1/topics`; `POST /kvs/v1/start_session` (201); `GET /kvs/v1/completed_sessions`; заголовок `Authorization: Bearer <token>`; коды 400 (битый JSON, пустые обязательные поля), 401, 403 (лимит сессий, чужая сессия, нет права), 404 (тема, сессия, пользователь), 409 (занятое имя на `add-user` и `dynamic-registration`).

### Обновлённые спецификации

`api/http/v1/auth/swagger.json`, `api/http/v1/question/public/swagger.json`, `api/http/v1/reporting/public/swagger.json` — после регенерации; модель тела ошибки в них — `httpx.ErrorResponse` со свойствами `status_code`, `err_msg`.

### Внутреннее (фронту не нужно)

`POST /kvs/v1/passed_topics` (reporting → question): ключ тела `students_ids` → `student_ids`. gRPC auth и события NATS меняют форму — потребителей вне монорепозитория нет.

## Трассировка

Сокращения: `AHA` — `specs/auth-http-access/spec.md`, `QHA` — `specs/question-http-access/spec.md`, `RHA` — `specs/reporting-http-access/spec.md`, `AGC` — `specs/auth-grpc-contract/spec.md`, `EC` — `specs/event-contract/spec.md`, `RD` — `specs/report-delivery/spec.md`, `PR` — `proposal.md`. Названия требований и сценариев — как в дельтах; все перечисленные требования и сценарии в дельтах есть. Нумерация задач — по `tasks.md`; циклы — «Порядок реализации».

| Требование / сценарий | Решение | Цикл; задачи |
|---|---|---|
| `AHA` «Единообразное тело ошибки»: «Ошибка аутентификации с JSON-телом», «Ошибка валидации в обработчике», «Пустой текст ошибки»; `QHA` — то же требование: «Ошибка валидации в обработчике», «Хранилище недоступно»; `RHA` — то же требование: «Ошибка без права», «Обработчик без субъекта токена» | D1 (1–3, 9) | A; 1.1–1.2, затем B, C, D; 2.1–2.2, 3.1–3.2, 4.1–4.2 |
| `AHA` «Единая таблица кодов ответов»: «Код по строке таблицы», «Ошибка вне таблицы» | D1 (1–3) | A; 1.1–1.2; строки в обработчиках — B, C, D; 2.1–2.2, 3.1–3.2, 4.1–4.2 |
| `AHA` «Публичные маршруты»: «Вход без токена» (200), «Публичный путь не требует токена» (без изменений — существующий L2 `TestDynamicRegistration`) | D7 | B; 2.1–2.2 |
| `AHA` «Отказ signin» `[З1]`: «Неизвестный пользователь», «Неверный пароль», «Сбой хранилища при входе» | D1 (7) | B; 2.1–2.2 |
| `AHA` «Авторизация по правам на маршрутах»: «Студент вызывает админ-эндпоинт» (middleware без изменений), «Ментор запрашивает свои группы», «Группы ментора без claims»; «Пустой список групп не является ошибкой»: «Ментор без групп»; REMOVED «Владелец запроса групп ментора» | D1 (1), D4 | B; 2.1 (`requireRights`), 2.3–2.4 |
| `AHA` «Именование полей пользователей» `[З2]`: «Вход и создание пользователя используют одно имя поля», «Обновление имени пользователя», «Список пользователей», «Имя студента в группах», «Идентификатор ментора»; «Старые поля в запросе» `[З7]`: «Запрос только со старым полем на входе», «Запрос только со старым полем при создании пользователя», «Запрос только со старым полем при обновлении» | D7 | B; 2.5–2.6 |
| `AHA` «Ответы роутера» `[З6]`: «Неизвестный путь», «Неверный метод» | D1 (8) | A; 1.1–1.2; «Неизвестный путь» на стенде — 2.3 |
| `QHA` «Повторное завершение сессии»: «Завершение завершённой сессии», «Чужая завершённая сессия» | D1 (5) | C; 3.1–3.2 |
| `QHA` «Обрабатываемая ошибка содержимого»: «Ответ без идентификатора вопроса», «Тема без вопросов», «Вопросы есть не по всем темам» | D1 (4) | C; 3.1–3.2 |
| `QHA` «Идентификаторы студентов в запросе пройденных тем»: «Запрос пройденных тем по идентификаторам» | D7 | C; 3.3–3.4 |
| `QHA` «Форма результата сессии в HTTP» `[З3-А]`: «Сданная сессия», «Истёкшая сессия» | D5 (4) | F; 6.1–6.2 |
| `RHA` «Отчёты ментора по субъекту токена»: «Ментор получает свои отчёты», «Отчёты без права недоступны», «Очередь переполнена» | D3, D1 | D; 4.1–4.2 |
| `AGC` «Ошибки через статус-коды»: «Пользователь не найден», «Студент не найден», «Пустой идентификатор», «Хранилище недоступно» | D2 (1–2) | E; 5.1–5.3 |
| `AGC` «Именование полей» `[З2]`: «Имена полей в сгенерированном коде», «Имя студента в группе» | D2 (1) | E; 5.2–5.3 |
| `AGC` «Опциональный ментор в связке»: «Студент без ментора» | D2 (5–6) | E; 5.1, 5.3–5.4 |
| `AGC` «Клиенты мапят коды в ошибки домена» `[З4]`: «NotFound из auth», «Остальные коды», «Транспортный сбой»; `AGC` «Ошибка клиента хранит sentinel-ошибку и причину»: «Цепочка сохраняется» | D2 (3–5) | A; 1.3–1.4 (включая адаптеры интроспекции); перенос тестов на новые типы — 5.3 |
| `RD` «Ответ auth без данных не приводит к падению»: «Пользователь не найден», «Группа не найдена», «Некорректный идентификатор», «Студент не найден»; `RD` «Результат сессии без получателя»: «Студент без ментора завершил сессию», «Ментор удалён до обработки события» — формулировка под статус-коды | D2 (5–7) | E; 5.1, 5.3–5.4 |
| `EC` «Единый версионированный контракт»: «Событие читается по контракту», «Строка outbox без версии», «Битое событие», «Дубликаты отсутствуют» | D5 (1, 5, 10) | A; 1.5–1.6 — F; 6.2–6.8 |
| `EC` «Событие завершения сессии»: «Одинаковые тексты вопросов», «Просроченная сессия», «Сессия без единого ответа» | D5 (3–5, 7) | F; 6.1–6.4 |
| `EC` «Порядок списков события» `[З8-А]`: «Порядок вопросов» | D5 (3) | F; 6.1–6.2 |
| `EC` «Отчёт по сессии строится по спискам события» `[З8]`: «Вопрос без ответа», «Отчёт по истёкшей сессии» | D5 (7) | F; 6.3–6.4 |
| `EC` «Событие готовности отчёта» `[З5]`: «Уведомление по контакту», «Субъект отчёта по сессии», «Тема письма» | D5 (2, 6–8) | F; 6.3–6.6 |
| `EC` «Событие динамической регистрации» `[З5]`: «Код регистрации доставляется», «Текстовое уведомление» | D5 (2, 8–9) | A; 1.5–1.6 — F; 6.5–6.8 |
| `PR`: swagger и drift-check `[З9]` | D6, D8 | G; 7.1–7.3 |
| `PR`: документация | D9 | G; 8.1–8.8 |

Вне спеки — пункты tooling (`contracts` в CI, установка генераторов): их трассировка идёт к брифу `study_platform-kkk.3` и `PR` (прецедент — `refactor-foundation`). Элементы без собственного сценария в дельтах: адаптеры интроспекции на sentinel-ошибке (D2, пункт 5) охраняет характеристический тест 1.3 — он держит существующий сценарий основной спеки `question-http-access` «Неаутентифицированный запрос отклонён» (невалидный токен → 401, а не 500); `occurred_at` (D5, пункт 1) — поле без потребителя, Open Questions.

## Границы слоёв

Направление зависимостей не меняется: `entities` ← `cases` ← `ports` / `adapters`; wiring — в `pkg/application`. Контракт событий, envelope ошибок и маппинг gRPC — инфраструктура toolkit; домен и cases её не знают, кроме одного исключения `[З4-А]`.

| Пакет | Слой | Изменение | Импорты |
|---|---|---|---|
| `toolkit/pkg/apperr` (новый) `[З4-А]` | toolkit | словарь из десяти sentinel-ошибок | stdlib, `github.com/pkg/errors` |
| `toolkit/pkg/httpx` | toolkit | `Error(w, err)`, упорядоченная таблица `[З4-А]`; `StatusMap` и `Error(w, err, m)` `[З4-Б]` | `[З4-А]` плюс `toolkit/pkg/apperr`; `[З4-Б]` без новых |
| `toolkit/pkg/port/http` | toolkit | `NotFound`/`MethodNotAllowed` через `WriteError` `[З6-А]`; сборка mux вынесена из `Start` в `handler()` | без новых |
| `toolkit/pkg/auth/client` | toolkit | таблица кодов в пяти методах; конструктор без изменений | `[З4-А]` плюс `toolkit/pkg/apperr`; `[З4-Б]` без новых |
| `toolkit/pkg/events/v1` (новый) | toolkit | конверт, типы, `Marshal`/`Unmarshal`, sentinel-ошибки пакета | stdlib, `github.com/pkg/errors` |
| `toolkit/pkg/broker/nats` (`dto.go`) | toolkit | удаляется | — |
| `toolkit/pkg/middleware` | toolkit | `[З4-А]` одна строка: `ErrUnauthorized` — ссылка на словарь | `[З4-А]` плюс `toolkit/pkg/apperr` |
| `*/internal/entities` | entities | `[З4-А]` имена-ссылки на словарь в `errors.go`; question — `SessionResult`; reporting — `SessionResult`; hub — значения констант `kind` и `FileName()` у `NormalEvent` (`events/v1` не импортируется) | `[З4-А]` плюс `toolkit/pkg/apperr` — новое исключение depguard |
| `question/internal/cases`, `auth/internal/cases` | cases | 422 в `CreateSession`; ветка `SignInCommand` `[З1-А]` | без новых |
| `*/internal/port/http/*` | port | `httpx.Error` вместо `errProcessing`; `[З4-Б]` таблица передаётся из `pkg/dto`; маршрут `mentor-groups` | `toolkit/pkg/httpx` |
| `auth/internal/port/grpc/private` | port | одна функция маппинга, `status.Error` | без новых |
| `reporting/internal/port/nats`, `notificationhub/internal/port/nats` | port | декодирование через `events/v1`; у hub — преобразование `content` в байты | `toolkit/pkg/events/v1` |
| `question/internal/adapter/storage/postgres` | adapter | конверт в outbox; запись `is_passed`/`comment` из `Status` | `toolkit/pkg/events/v1` вместо `toolkit/pkg/broker/nats` |
| `reporting/internal/adapter/auth_service`, `question/internal/adapter/introspector/auth_service` | adapter | интроспекция — по sentinel-ошибке клиента (A, 1.4); остальные методы — ошибки клиента вместо `Error.message` (E, 5.4) | без новых; `[З4-Б]` — таблица перевода в каждом |
| `auth/internal/adapter/message_broker/nats`, `reporting/internal/adapter/message_broker/nats` | adapter | кодирование через контракт; интерфейс публикатора | `toolkit/pkg/events/v1` |
| `*/pkg/dto` | — | удаляются `error_dto.go` ×3 и четыре мёртвых файла событий; переименования D7; `[З4-Б]` таблица статусов сервиса | `[З4-Б]` плюс `internal/entities`, `toolkit/pkg/httpx`, `toolkit/pkg/middleware` |

Не меняются: `toolkit/pkg/accessor`, `toolkit/pkg/port/grpc`, `toolkit/pkg/port/nats`, `toolkit/pkg/broker/nats/publisher`, `toolkit/pkg/question/client` (кроме поля `student_ids`), `pkg/application` всех сервисов (передают те же адаптеры).

Обобщения для двух и более сервисов — envelope ошибок, таблица статусов `[З4-А]`, маппинг gRPC, контракт событий — живут в `toolkit`. При `[З4-Б]` таблица статусов и перевод sentinel-ошибок — по одному экземпляру на сервис.

## Доменная модель

Машина состояний сессии, команды auth и очередь reporting не меняют ролей; меняются правила, по которым они считают и отвергают.

- **question, `Session` (машина состояний).** Состояния и переходы прежние. `CompletedSessionState` считает `Status`, `Score` и списки `Questions`, `Answers`; инварианты — D5, пункт 4. `SetUserAnswer` в `CompletedSessionState` по-прежнему возвращает `ErrInvalidState` до изменения данных — теперь это 409, а не 500. Списки заполняются и для истёкшей сессии.
- **question, `CreateSession`.** Новое правило: сессия не создаётся без вопросов — `ErrUnprocessableEntity` до сохранения; при нескольких темах достаточно вопросов хотя бы по одной.
- **question, `SessionResult`.** Флаги `IsSuccess`, `IsExpire` и строка `Grade` заменяются перечислением `Status` и числом `Score`: статус и оценка — одно состояние, а не три независимых поля. Метод домена отдаёт прежний текст для колонки `comment` и поля `grade` `[З3-А]`.
- **reporting, `SessionResult`.** Списки по `question_id` вместо map с текстовым ключом; `Status`, `Score` вместо `Resume`; `SetMessageType()` ставит `report.session_result` без ФИО, `Kind()` остаётся `report.<kind>`. Валидация ослабляется: `answers` может быть пустым `[З8]`, `questions` — нет.
- **reporting, `ReportingService`.** Переполнение очереди в `GetPassedTopicsByGroups` — явный отказ `ErrServiceUnavailable`; `DeliverySessionResult` остаётся блокирующим — для NATS-потребителя это противодавление. Инвариант «операции после `Stop` возвращают ошибку» не меняется.
- **auth, `SignInCommand`** `[З1-А]`. Неизвестный пользователь и неверный пароль — один исход `ErrInvalidPassword`: команда не сообщает, существует ли имя.
- **auth, `GetMentorGroupsCommand`.** Домен не меняется: единственный вход — субъект токена, проверка принадлежности уходит из порта вместе с параметром пути.
- **notificationhub, `NormalEvent`.** Форма не меняется (`payload []byte`); `kind` проверяется по локальным константам, их значения для отчётов совпадают с контрактными `kind` (D5, пункт 8); новый метод `FileName()` считает `<kind>.<format>`. Цепочка нотификаторов не меняется.

## Модель ошибок

Новые sentinel-ошибки: `toolkit/pkg/events/v1` — `ErrMalformed`, `ErrUnsupportedVersion`, `ErrEventTypeMismatch`; `ErrServiceUnavailable` — в словаре `[З4-А]` или в `reporting/internal/entities/errors.go` `[З4-Б]`; `[З4-А]` — словарь `apperr` из десяти (D1, пункт 2).

| Слой | Ошибка | Источник | Транспорт |
|---|---|---|---|
| toolkit `httpx` | строки таблицы D1 | `httpx.Error(w, err)` | `{"status_code","err_msg"}` по строке; `err_msg` — текст sentinel-ошибки строки |
| toolkit `httpx` | прочее | незнакомая ошибка, `ErrInternal`, `accessor.ErrAssertion` | 500, текст `internal error` |
| toolkit `port/http` | — | неизвестный путь, неверный метод `[З6-А]` | 404 / 405 через `WriteError` |
| auth, gRPC-сервер | таблица D2 (2) | ошибки команд и приведения типа | `status.Error` с текстом `err.Error()` |
| toolkit `auth/client` | таблица D2 (3) | статус-коды и транспортные ошибки | sentinel-ошибка словаря `[З4-А]` или пакета клиента `[З4-Б]` — в цепочке; текст статус-кода — в сообщении |
| question `cases` | `ErrUnprocessableEntity` | `CreateSession` без вопросов | 422 |
| question `entities` | `ErrInvalidState` | повторное `SetUserAnswer` в `CompletedState` | 409 |
| question `entities` | `ErrUnprocessableEntity` | `NewUserAnswer` без `question_id` | 422 (sentinel-ошибка доходит до таблицы) |
| reporting `entities` | `ErrServiceUnavailable` | очередь задач заполнена | 503 |
| auth `cases` | `ErrInvalidPassword` `[З1-А]` | неизвестный пользователь, неверный пароль | 401 |
| toolkit `events/v1` | `ErrUnsupportedVersion` | `version != "1"`, включая пустую (строка старого формата); проверяется первой после разбора JSON | подтверждение и предупреждение у потребителя |
| toolkit `events/v1` | `ErrMalformed`, `ErrEventTypeMismatch` | битый JSON, несоответствие типа | подтверждение и запись ошибки у потребителя, без повторной доставки |
| адаптеры reporting, cases | `ErrNotFound` | `GetLinkedUsers`: нет ментора или студента | терминальный исход без отчёта, Warn |
| адаптеры question, reporting | `ErrInvalidParam`, `ErrInternal` | прочие статус-коды auth | ошибка задачи |
| адаптеры интроспекции question, reporting | `middleware.ErrUnauthorized`, `ErrInternal` | `Unauthenticated` от auth — по sentinel-ошибке клиента; иной исход | 401; 500 |

- Все обёртки — `github.com/pkg/errors` с сохранением цепочки. Тексты обёрток HTTP наружу не отдаются: 4xx несёт текст sentinel-ошибки строки, 500 — `internal error`; тексты gRPC-статусов — внутренний транспорт, до потребителя они доходят в сообщении ошибки клиента.

## Швы для тестов

Существующие сигнатуры не меняются, если не указано иное. Скелет с `panic("not implemented")` нужен для новых сигнатур: `httpx.Error` (при `[З4-Б]` — также `httpx.StatusMap`), функции и методы `events/v1`, `Status`/`Score`/списки `SessionResult` обоих сервисов, ветка `default` в `GetPassedTopicsByGroups`, `handler()` в `toolkit/pkg/port/http` `[З6-А]`, `FileName()` у `NormalEvent` и в интерфейсе `Event` hub (задача 6.5). Объявления словаря `toolkit/pkg/apperr` `[З4-А]` логики не содержат — тестировщик вносит их вместе со скелетом `httpx.Error` (задача 1.1). Скелеты вносит тестировщик вместе с тестами; остаточные ловит гейт оркестратора (`grep`).

**Изолированные — toolkit, без инфраструктуры.**

| Что | Шов | Наблюдаемое |
|---|---|---|
| `httpx` | `httptest.NewRecorder`; sentinel-ошибки локальные (для проверки строк таблицы) `[З4-Б]` или словаря `[З4-А]` | каждая строка таблицы → свой статус, тело `{"status_code": N, "err_msg": …}`, `Content-Type: application/json`; на ошибке, завёрнутой через `pkg/errors`, `err_msg` — текст sentinel-ошибки строки без текста обёртки; незнакомая ошибка → 500 и `internal error`; ключ `err_msg` присутствует и с пустым значением |
| Роутер `[З6-А]` (тестов нет) | внутренний тест пакета `toolkit/pkg/port/http`: `handler()` — собранный mux (по образцу `handler()` в `toolkit/pkg/port/health`; сборка вынесена из `Start`); запрос по несуществующему пути и запрос с неверным методом | 404 и 405 с телом `{"status_code": N, "err_msg": "not found" / "method not allowed"}` и `Content-Type: application/json` |
| Генерация proto | `task grpc:generate`; `grep` по `api/grpc/v1/auth.pb.go` | есть `UserId`, `GroupId`, `MentorId`, `StudentId`; нет `UserID`, `LinkedID`, `MentorID`, `GroupID` |
| `events/v1` | `NewEnvelope`, `Marshal`, `Unmarshal`, типизированные методы | round-trip; чужая `version` и сообщение без `version` → `ErrUnsupportedVersion` — в том числе когда нет и остальных полей конверта; битый JSON, отсутствующее поле конверта → `ErrMalformed`; несоответствие `event_type` методу → `ErrEventTypeMismatch`; значение вне перечисления → `ErrMalformed` |
| Клиент toolkit `[З4]` — `AGC` «NotFound из auth», «Остальные коды», «Транспортный сбой», «Цепочка сохраняется» | loopback-слушатель `net.Listen("tcp", "127.0.0.1:0")` под `grpc.NewServer()` с фейковым `AuthServiceServer`, возвращающим `status.Error`; клиент — `client.New(<адрес слушателя>)` без опций: значения по умолчанию подставляются, обработка опций конструктора (Non-Goals) тестом не затрагивается | четыре кода → четыре sentinel-ошибки; остановленный сервер → `ErrInternal`; после обёртки через `pkg/errors` `errors.Is` находит sentinel-ошибку, текст причины — в сообщении |
| Интроспекция — характеристический, зелёный до и после 1.4 (задача 1.3) | reporting: фейковый сервер, `Introspect` → `status.Error(Unauthenticated, …)`, помощник `newAuthServiceUnderFake` (`reporting/internal/adapter/auth_service/auth_test.go:66-89`, учётные данные переданы явно); question: `NewAuthService(<адрес loopback-слушателя>)` — у конструктора опций нет, он не меняется | `errors.Is(err, middleware.ErrUnauthorized)`; `Internal` и остановленный сервер → `ErrInternal`. Охраняет сценарий «Неаутентифицированный запрос отклонён» основной спеки `question-http-access` |

**Сервисы, изолированно.**

| Что | Шов | Наблюдаемое |
|---|---|---|
| `requireRights` (тестов нет) | внутренний тест пакета `toolkit/pkg/port/http`: `p.requireRights([]string{…})` + запрос с claims без права и без claims | 403 и 500 с `err_msg`; обработчик не вызван |
| Обработчики auth | стиль `auth/internal/port/http/public/server_test.go:20-112` (chi + `httptest` + claims в контексте + gomock) | signin → 200 и `token`; `[З1-А]` отказ → 401 с одинаковым телом в обоих случаях, сбой хранилища → 500; mentor-groups по субъекту, без claims → 403, ментор без групп → 200 и `[]`; каждая sentinel-ошибка таблицы → свой статус; `username` в запросах и ответах, `[З2-А]` `students[].username` и `mentor_id`; запрос только со старым полем `[З7-А]` — 400 на signin и add-user, 200 без изменений на update-user |
| Обработчики question public и private, reporting (тестов нет) | то же; мок `Service` возвращает sentinel-ошибку | 409 по `ErrInvalidState`; 422 по ответу без `question_id` без вызова сервиса; ошибка вне таблицы → 500 с `internal error`; 202 с пустым телом; 503; 403 |
| `cases` question | `question/internal/cases/session_service_base_test.go`: storage-мок возвращает `[]`; вопросы есть по одной из тем; `CompleteSession` для чужой завершённой сессии | `ErrUnprocessableEntity`, `StoreSession` не вызан; сессия из имеющихся вопросов создаётся; `ErrForbidden` |
| Форма результата в HTTP `[З3-А]` (тестов нет) | обработчики question public: `complete_session`, `completed_sessions` | `is_success` и `grade` — прежние значения (`"75.00 percents"`, `"session expired"`); зелёный до и после цикла F |
| `student_ids` — `QHA` «Запрос пройденных тем по идентификаторам» (тестов нет) | приватный обработчик `/passed_topics`; клиент `toolkit/pkg/question/client` — `httptest.Server` ловит тело запроса | ключ тела — `student_ids`; сервис вызван с идентификаторами |
| Переполнение очереди — `RHA` «Очередь переполнена» | `cases.NewReportingService(…, workersLimit 1, queueLimit 1, …)`; мок `AuthClient.GetMentorGroups` перед блокировкой закрывает канал `started` и ждёт `release`; вызов 1 → ожидание `started` → вызовы 2 и 3 | первый и второй — `nil`, третий — `ErrServiceUnavailable`; после закрытия `release` отправлены два отчёта. Детерминировано: сигнал `started` означает, что воркер взял первую задачу и вошёл в `GetMentorGroups` (`reporting/internal/cases/reporting_service.go:120-128`), буфер свободен для второй; без сигнала вторая задача могла попасть в занятый буфер и сразу в `default` — мнимый 503 |
| Домен question (вся логика) | `NewCompletedSessionState` с двумя вопросами одного текста; истёкшая сессия; сессия без ответов | два элемента `Questions` с разными `question_id`; `expired` и `Score = 0`; `passed`/`failed` по порогу; `[З8-А]` порядок по возрастанию `question_id` |
| Домен reporting (тестов нет) | `entities.NewSessionResult(…)` со списками | пустой `Answers` допустим `[З8]`, пустой `Questions` — ошибка |
| Сервер gRPC auth | прямой вызов метода + gomock `CommandFactory` (есть: `auth/internal/port/grpc/private/server_test.go:16-126`) | `status.Code(err)` по таблице; успех без `Error` (поля нет — проверяет компилятор); `GetMentorGroups` → `username` `[З2-А]`; `GetLinkedUsers` для студента без ментора — статус OK с пустым `recipient` |
| Адаптер reporting (задачи 5.1, 5.3–5.4) — `RD` «Пользователь не найден», «Группа не найдена», «Некорректный идентификатор», «Студент не найден»; `AGC` «Студент без ментора» | случаи «auth error» в `reporting/.../auth_test.go` (`:117-143`, `:192-199`, `:235-242`) переписываются с `Error{Message}` на статусы | `errors.Is` до sentinel-ошибки сервиса; `NotFound` → `ErrNotFound`; `InvalidArgument` → `ErrInvalidParam`; `GetLinkedUsers` без ментора → `ErrNotFound` |
| HTML reporting (тестов нет) — `EC` «Вопрос без ответа», «Отчёт по истёкшей сессии» | `representer.NewRepresenter()` + `entities.NewSessionResult(…)`, затем `SetMessageType()` — как в `eventProcessing` (`reporting/internal/cases/reporting_service.go:293`); без него `Kind()` свежего результата — «notification about finished session» и стратегии нет (`representer.go:36-38`) | два вопроса одного текста присутствуют оба, ответ у каждого свой, порядок равен списку; без ответа — «Ответ не дан»; истёкшая — «Время истекло» |
| Cases reporting, `DeliverySessionResult` (тестов нет) — те же два сценария `EC`, «публикуется событие готовности отчёта» | `cases.NewReportingService(…)` с моками `MessageBroker`, `AuthClient`, `QuestionClient` (`reporting/internal/cases/testdata`) и настоящим репрезентером; вход — `entities.SessionResult` с пустым `Answers` и с `expired` | `ReportEvent` вызван один раз в каждом случае, `Kind()` события — `report.session_result` |
| Издатели reporting и auth (тестов нет) | адаптер принимает интерфейс `{Publish(ctx, subject, []byte) error}` вместо `*publisher.Publisher` (конкретный тип ему удовлетворяет; интерфейс вносит разработчик в 6.2 — эквивалентная замена) | субъект `report.session_result`, `report.<kind>`, `report.short_password`; тело читается как `ReportReady` / `DynamicRegistrationStarted`; у `ReportReady` `kind` — без префикса `report.` (`session_result`) |
| Hub (тестов нет) | consumer: мок `MessageService`, на вход — конверт, собранный `events/v1`; домен: `NewNormalEvent` и `FileName()` в `notificationhub/internal/entities`; письмо: внутренний тест пакета `base` для `createEmailWithAttachment` (`notificationhub/internal/adapter/notifier/mail/base/notifier.go:136`, функция неэкспортируемая); Telegram — через `FileName()`: `NewTelegramNotifier` при создании звонит в Telegram (`NewBotAPI` → `getMe`, `telegram-bot-api/v5@v5.5.1/bot.go:39-68`), `bot.Send` конкретный — внутренний тест невозможен, оба нотификатора берут имя у одного метода | `ReportReady` → событие уходит в сервис: `Kind()` равен `kind` события, `Format()` — `format`, `Payload()` — байты `content`; `DynamicRegistrationStarted` → `report.short_password`, `text`; битое → сервис не вызан; `FileName()` — `session_result.html`, `passed_topics.html`, `report.short_password.text`; в письме тема — `Kind()` `[З5-А]`, имя вложения — `FileName()`, байты равны `Payload()` |

**L1 (`KVS_TEST_L1`, стенд: `TEST_PG_CONN`, `TEST_NATS_CONN`)** — файлы с тегом `KVS_TEST_L1`.

| Что | Шов | Наблюдаемое |
|---|---|---|
| Outbox question | `makeDB` (`question/internal/adapter/storage/postgres/storage_test.go:32`), `StoreSession` завершённой сессии | `kvs.outbox.payload` читается через `events/v1`: идентификаторы, статус, оценка; метка `kvs.outbox.type` — `SessionResultEvent` |
| Издатель question (тест есть — переписывается в 6.1) | `question/internal/adapter/message_broker/nats/publisher_test.go` (`:16,53,74`): полезная нагрузка собирается `NewEnvelope` + `Marshal`, публикуется, прочитывается `Unmarshal` + `SessionCompleted()` | тело на `sessions.result` читается контрактом; импорт `toolkit/pkg/broker/nats` из теста удалён (пакет исчезает в 6.8); зелёный до и после 6.2 — издатель публикует байты как есть |
| Consumer reporting | `HandleMessage` с `nats.Msg` из реального pull-потребителя (in-memory stream, `Fetch`) + мок `port.Service` | корректное событие → `DeliverySessionResult` с декодированным результатом; чужая `version` и сообщение без `version` → сервис не вызан, повторной доставки нет (второй `Fetch` ждёт до таймаута); битое — то же |

**L2 (`KVS_TEST_L2`)** — на стенде профиля `l2`. Условие таблицы: notificationhub живой, поэтому новые сценарии строятся на студентах **без группы** — получателя нет, отчёт не формируется (`reporting/internal/cases/reporting_service.go:227-235`), побочных отправок нет.

| Сценарий | На стенде | Как |
|---|---|---|
| signin → 200 и токен | да | ассерт в `getJwt` |
| `username` в signin, add-user, update-user, users | да | помощники уже шлют эти имена — правит тестировщик (`test/l2/question_l2_test.go:520,548,1080,1564,1570`); негатив: signin с `login` → 400 |
| mentor-groups без параметра; старый путь → 404 | да | `test/l2/auth_l2_test.go:171-198`, `test/l2/question_l2_test.go:1524-1620`; `auth_l2_test.go:140-169` удаляется — сценарий снят |
| повторное завершение → 409, данные не меняются | да | завершить (200) → повторно (409, `err_msg`) → `/completed_sessions`: одна сессия, тот же результат. Существующий `TestCompleteSessionTwiceFailure` (`question_l2_test.go:206`) повторного завершения не проверяет, несмотря на имя |
| passed-topics → 202, тело пустое | да | `question_l2_test.go:1711` |
| тело любой ошибки содержит `err_msg` | да | 401 без токена на трёх сервисах; 400 на битом JSON; 403 без права |
| ответ без `question_id` → 422, сессия остаётся активной | да | затем корректное завершение → 200 |
| тема без вопросов → 422 | нет | в сидах у всех трёх тем по 30 вопросов (`question/deploy/migrations/postgres/1750010158_base_questions.up.sql`) → изолированно |
| очередь переполнена → 503 | нет | нужно больше 105 незавершённых задач при остановленном auth — зависит от времени, останавливает контейнер → изолированно |
| чужая `version` события; коды gRPC; два вопроса с одинаковым текстом | нет | изолированно и L1 (таблицы выше) |

В задаче 9.1 добавляются: `go vet` с тегами `KVS_TEST_L1,KVS_TEST_L2` (тегированные тесты должны компилироваться), `GOFLAGS=-count=1 task l1_test`, локальный `task contracts:check`.

**Tooling** (job `contracts`, установка генераторов) — юнит-тестов нет: проверяется прогоном job и тестами `test/ci`, которые уже читают `ci.yml` и `taskfile.yml`.

## Порядок реализации

Каждый цикл — tests → impl: тестировщик пишет тесты по швам и скелеты (красные), разработчик реализует по этому дизайну (зелёные). На границе цикла — зелёные `go build ./...`, unit-тесты, lint. Нумерация задач — по `tasks.md`.

| Цикл | Состав | Зависит от | Швы |
|---|---|---|---|
| A. Toolkit | 1.1–1.2 (`httpx`, роутер `[З6-А]`, словарь `[З4-А]`), 1.3–1.4 (клиент и оба адаптера интроспекции), 1.5–1.6 (`events/v1`) | — | изолированные toolkit, адаптеры интроспекции |
| B. auth HTTP | 2.1–2.2 (signin), 2.3–2.4 (mentor-groups), 2.5–2.6 (переименования) | A | обработчики auth, `requireRights` |
| C. question HTTP | 3.1–3.2 (public и private, 409, 422), 3.3–3.4 (`student_ids`) | A | обработчики question, `cases` question |
| D. reporting HTTP | 4.1–4.2 (202, 503, 403) | A | обработчики reporting, переполнение очереди |
| E. gRPC | 5.1 → 5.2 → 5.3 → 5.4 | A | сервер, адаптеры, генерация |
| F. События | 6.1–6.8 (question → reporting → hub → auth) | A | домен, outbox (L1), consumer, HTML, издатели, hub |
| G. Контракты и документация | 7.1–7.3 (контракты), 8.1–8.8 (md, ADR) | B–F | тесты контракта, `test/ci` |
| H. Проверка | 9.1–9.3 | G | L2 |

Порядок A → B → C → D → E → F → G → H.

- HTTP-коды зависят от `httpx`, события — от контракта, поэтому A первый.
- gRPC (E) раньше событий (F): объём меньше, межсервисная согласованность восстанавливается раньше. События — последняя кодовая группа: наибольшая и затрагивает пакеты без тестов (hub целиком, порты reporting). Если прогон F велик, он делится на F1 (6.1–6.2) и F2 (6.3–6.8).
- Swagger (G) после всех кодовых групп: аннотации пишутся один раз по конечным путям, кодам и DTO.
- Между циклами сервисы согласованы: после A клиент toolkit и оба адаптера интроспекции различают отказ по sentinel-ошибке (1.4). Рассогласование живёт только внутри циклов: в E сервер уже отвечает статус-кодами (5.2), а адаптеры ещё разбирают `Error.message` (до 5.4); в F продюсеры и потребители событий меняются по очереди (6.2 → 6.4 → 6.6 → 6.8). L2 выполняется в H.
- Правки CI (`ci.yml`, `taskfile.yml`) идут отдельными коммитами и не смешиваются с бизнес-изменениями (правило Style в `AGENTS.md`).

## Паттерны

Новых паттернов нет — одобрение владельца не требуется.

| Паттерн | Применение |
|---|---|
| options | не применяется в этом change: конструктор клиента gRPC toolkit и порты не меняются |
| command, factory | auth: `CommandFactory` и команды — роли прежние; `[З1-А]` меняет одну ветку `SignInCommand` |
| state | question: машина состояний сессии не меняется; `CompletedSessionState` считает `Status` и `Score` |
| chain of responsibility | notificationhub: цепочка нотификаторов не затрагивается |

Разбор события по `event_type` — три типизированных метода конверта, без реестра и диспетчера. Словарь ошибок `[З4-А]` — та же модель sentinel + `pkg/errors` в другом месте объявления.

## Risks / Trade-offs

- **Синхронный релиз с фронтом** → до готовности фронта main несовместим со старым фронтом; принято владельцем. Состав изменений — «Контрактный диф для фронтенда», порядок — Migration Plan.
- **Удаление `Error` из proto бинарно несовместимо** → потребители только в монорепозитории и обновляются тем же change; смешанные версии не поддерживаются (Migration Plan).
- **Метка в `kvs.outbox.type` (`SessionResultEvent`) расходится с `event_type` конверта (`SessionCompleted`)** → метка внутренняя, наружу не отдаётся; переименование заблокировало бы публикацию старых строк (D5, пункт 5). Расхождение зафиксировано здесь и в ADR контракта событий.
- **Строки outbox, записанные до релиза, не обрабатываются новым потребителем** (нет `version`) → подтверждение с предупреждением, отчёт не формируется; выкладка — при пустом outbox (Migration Plan).
- **Отчёты по истёкшим сессиям и по сессиям без единого ответа начинают приходить менторам** `[З8]` → изменение поведения, видное получателю; сегодня эти отчёты теряются молча. Нужно подтверждение владельца; шаблон уже предусматривает статус «Время истекло». При отказе 6.4 сохраняет сегодняшнее отклонение.
- **Тема письма — `session_result` или `passed_topics` вместо `report.session_result_<ФИО>`** `[З5-А]` → следствие переноса темы в kkk.6: тема ставится из `Kind()` (`notificationhub/internal/adapter/notifier/mail/base/notifier.go:144`). До его мержа ментор различает отчёты по вложению, не по теме. Если промежуток неприемлем — поле `title` переносится в kkk.3; меняются только D5 (2, 8), задачи 6.4, 6.6 и сценарий «Тема письма».
- **Контракт событий несовместим в обе стороны** → сообщение старого формата, оставшееся в стриме на момент переключения, новый потребитель подтверждает и не обрабатывает; в обратную сторону старый reporting подтверждает новое сообщение молча. Все четыре сервиса выкладываются одним релизом при пустых outbox и стримах (Migration Plan); несоблюдение условия — потеря отчётов и кодов регистрации без повторной доставки.
- **Тексты обёрток не уходят клиенту: 4xx несёт текст sentinel-ошибки строки, 500 — `internal error`** → фронт различает отказы по статусу и тексту строки («not found», «unprocessable entity»), а не по внутреннему контексту обёрток; цепочка остаётся в журнале и спане сервиса. З1 выполнено по построению: тело 401 одинаково при любых текстах обёрток.
- **Signin: 401 в обоих случаях отказа** `[З1-А]` → фронт теряет различие «нет пользователя» и «неверный пароль» намеренно: закрывается проверка существования имён.
- **Новое исключение в правиле импортов** `[З4-А]` → одно вхождение в список `entities`, ADR, правило в `AGENTS.md`; словарь — единственный пакет toolkit, который `entities` вправе импортировать. При отказе — вариант Б без смены правил.
- **Job `contracts` загружает `protoc` с GitHub Releases** `[З9-А]` → риск 504 при загрузке (`study_platform-dro`); релиз и активы проверены (D6). При отказе — вариант Б.
- **Выход генераторов зависит от версий инструментов** → версии закреплены в переменных taskfile и ставятся одной задачей для CI и локально; `swag@latest` уходит из документации.
- **Hub не имеет тестов** → тесты по швам пишутся с нуля; потребитель и письмо проверяются изолированно, без живой доставки.
- **L2 шлёт реальные письма** → новые сценарии строятся на студентах без группы: получателя нет, отчёт не формируется.
- **`DeliverySessionResult` блокируется при переполнении очереди** → осознанно: противодавление для NATS-потребителя вместо горячего цикла досдач; 503 — только у HTTP.
- **Часть сценариев на стенде не воспроизводится** (тема без вопросов, переполнение очереди, чужая версия события, два вопроса с одинаковым текстом) → проверяются изолированно и на L1 (таблица L2); в bd записывается, какие сценарии проверены не на стенде.
- **Цикл F — самый большой и затрагивает пакеты без тестов** → идёт последним из кодовых, делится на F1 и F2.

## Migration Plan

- **События — один релиз, смешанные версии не поддерживаются.** Миграций стримов и потребителей NATS нет: субъекты `sessions.result`, `report.session_result`, `report.passed_topics`, `report.short_password` попадают под существующие фильтры `sessions.*` и `report.>` (`toolkit/nats/migrations/cmd/main.go:147,156-165`). Форма сообщения меняется у всех продюсеров, поэтому question, reporting, notificationhub и auth выкладываются вместе — как gRPC. Исход сообщения при смешении версий:

  | Потребитель | Сообщение | Исход |
  |---|---|---|
  | старый reporting | конверт question (`event_type` `SessionCompleted`) | ветка `default`: подтверждение без записи об ошибке — отчёт потерян молча (`reporting/internal/port/nats/consumer.go:50-51,82-86`) |
  | старый hub | конверт reporting или auth | `payload`-объект не читается как `[]byte`: подтверждение с ошибкой в журнале (`notificationhub/internal/port/nats/consumer.go:44-50`) |
  | новый reporting, новый hub | сообщение старого формата (без `version`) | `ErrUnsupportedVersion`: подтверждение с предупреждением |

- **Условие выкладки.** Остановить старые question и auth, дождаться, пока старые reporting и hub выберут стримы (reporting — продюсер для hub), остановить их, проверить три условия и только затем запускать новые образы: (1) в `kvs.outbox` нет строк с `published = FALSE`; (2) у `session-consumer` (стрим `session_stream`) нет непоставленных (`num pending`) и доставленных без подтверждения (`num ack pending`) сообщений; (3) то же у `report-consumer` (стрим `report_stream`) — `nats consumer info <стрим> <потребитель>`. Проверка имеет смысл только при остановленных продюсерах: сообщение, опубликованное после неё, останется старого формата.
- **Несоблюдение условия.** Каждое сообщение старого формата, не потреблённое к моменту переключения, новый потребитель подтверждает и не обрабатывает: отчёт по сессии не формируется, письмо с отчётом и код регистрации не отправляются, повторной доставки нет — подтверждённое сообщение не вернётся и при `MaxDeliver = -1`. Для пользователя: ментор не получает отчёт по завершённой сессии, регистрирующийся — код. Единственный след — предупреждение в журнале потребителя.
- **Outbox.** Строки старого формата (без `version`) новый потребитель подтверждает с предупреждением, отчёт по ним не формируется. Метка в `kvs.outbox.type` не меняется, поэтому старые строки не блокируют публикацию новых.
- **gRPC.** Все потребители — в монорепозитории и выкладываются вместе с auth. Смешанные версии не поддерживаются: новый клиент со старым сервером принимает ответ с `Error` за статус OK без ментора и пропускает отчёт.
- **HTTP.** Путь `GET /auth/v1/{user_id}/mentor-groups` перестаёт существовать (404); фронт переходит на `GET /auth/v1/mentor-groups` в том же релизе. Судьба старых полей `login`/`name` — по `[З7]`.
- **Откат** — revert и повторная выкладка прежних образов всех четырёх сервисов вместе, при том же условии: новые продюсеры остановлены, новые потребители выбрали стримы, outbox пуст. Иначе сообщения нового формата теряются: старый reporting подтверждает их молча (`event_type` `SessionCompleted` уходит в `default`, `reporting/internal/port/nats/consumer.go:50-51,82-86`), старый hub — с ошибкой разбора в журнале (`notificationhub/internal/port/nats/consumer.go:44-50`); отчёты и коды регистрации по ним не уходят.
- **Для разработчика** меняется установка генераторов: `task contracts:tools` ставит закреплённые версии, `task contracts:check` локально повторяет job CI.

## Open Questions

- **Разыменование результата без проверки `nil`.** В `GetLinkedUsers` после проверки `res != nil` (`auth/internal/port/grpc/private/server.go:105-116`) результат разыменовывается уже без неё (`:118`); может ли `Exec` вернуть `nil` без ошибки, не установлено. Вопрос к критику и владельцу: завести отдельный баг или покрыть в задаче 5.2, которая переписывает эти строки. На спеку, подход и разбиение не влияет.
- **`occurred_at` — поле без потребителя** (решение — на гейте спеки). Проблема: конверт несёт `occurred_at` (`specs/event-contract/spec.md:11`; D5, пункт 1), пакет проверяет его формат, но ни один потребитель поле не читает и сценария с ним нет — поле и одна проверка без требования. Варианты: **(А)** оставить как наблюдаемость — время события видно в теле сообщения при разборе инцидента, а когда появится потребитель (например, дедуп или срок годности события в kkk.6), поле уже в контракте; **(Б)** убрать до появления потребителя. Цена: (А) — одно поле в конверте, одна проверка RFC 3339 в `Unmarshal`, один аргумент `NewEnvelope` у трёх продюсеров; (Б) — минус поле, проверка и аргумент; при появлении потребителя поле добавляется аддитивно, без смены версии (незнакомое поле потребитель игнорирует). Рекомендация: (Б) — по стандарту простоты поле без потребителя лишнее, а возврат ничего не стоит. Места, которые меняет (Б): `specs/event-contract/spec.md:11`, D5 (пункты 1, 5, 9), задачи 1.5–1.6 (сигнатура `NewEnvelope`, проверка RFC 3339), 6.2, 6.4, 6.8 (вызов `NewEnvelope`), швы `events/v1` и outbox; сценарии не меняются.

