# Design: unify-http-errors

## Context

Мотивация — в `proposal.md` (Why). Здесь только состояние, которое определяет решения части 1. Утверждения сверены с кодом на `c03671e`; посылки о swag — из исходного дизайна (эксперимент на копии репозитория, swag v1.16.4). Пути относительны к корню репозитория. Исходный дизайн на все четыре части — `openspec/changes/unify-contracts/design.md` на ветке `user/nvmaslenko/kkk.3`; номера его решений сохранены (D1, D3, D4, D7–D9), чтобы сверять формулировки.

**Модель ошибок HTTP.** Тело ошибки пишут в двух формах. Middleware — через единственную функцию toolkit: `httpx.WriteError(w, status, msg)` пишет `{"status_code","err_msg"}` (`toolkit/pkg/httpx/error.go:13-17`); её вызывают интроспекция (`toolkit/pkg/middleware/introspection.go:51,61,64`) и `requireRights` (`toolkit/pkg/port/http/http_port.go:137,141`). Обработчики — четырьмя копиями `errProcessing` (`auth/internal/port/http/public/server.go:763-793`, `question/internal/port/http/public/server.go:418-446`, `question/internal/port/http/private/server.go:141-165`, `reporting/internal/port/http/public/server.go:107-133`) через три `ErrorDTO` с `json:"error_message,omitempty"` (`{auth,question,reporting}/pkg/dto/error_dto.go:14`). Ключ исчезает при пустом сообщении, тексты обёрток уходят клиенту: в 404 и 500 — вместе с текстом драйвера БД (`question/internal/adapter/storage/postgres/storage.go:368,373`); ветки в копиях разные: в reporting нет 403, в question `accessor.ErrAssertion` → 403 (`question/.../server.go:427`; недостижимо — claims ставит middleware). Роутер на неизвестный путь отвечает текстом chi по умолчанию (`404 page not found`), не JSON.

**Коды на текущем коде.** signin: успех — 201 (`auth/.../http/public/server.go:173`); неизвестный пользователь — 404 (`ErrNotFound`, `auth/internal/cases/command/signin_command.go:51-57` → `server.go:777-778`); неверный пароль — 500 (`ErrInvalidPassword` не мапится, сваггер объявляет 401 — `signin_command.go:67-72`, `server.go:115,770-781`). `passed-topics` — 200 с пустым телом (`reporting/.../http/public/server.go:104`); при заполненной очереди задач запрос блокируется — в `select` нет `default` (`reporting/internal/cases/reporting_service.go:202-204`); `ErrForbidden` в обработчике reporting — 500 (`server.go:114-121`). Повторное завершение сессии — 500 (`ErrInvalidState` без маппинга, `question/internal/entities/completed_session_state.go:52-54` → `server.go:425-434`); ответ без `question_id` — 400 (ошибка `NewUserAnswer` переоборачивается в `ErrInvalidParam`, `question/.../server.go:286-293`); тема без вопросов — 400 (`ErrInvalidParam`, `question/internal/entities/init_session_state.go:33-35`).

**Правила импортов и sentinel-ошибки.** Depguard (`.golangci.yml:34-84`): `entities` и `cases` не импортируют toolkit (исключение для `cases` — `toolkit/pkg/tracer`); `port` и `adapter` импорти toolkit разрешён. В этой части правила не меняются. Sentinel-ошибки объявлены в каждом сервисе (`auth/internal/entities/errors.go:6-12`, `question/internal/entities/errors.go:8-13`, `reporting/internal/entities/errors.go:8-12`); 401 от middleware — `middleware.ErrUnauthorized` (`toolkit/pkg/middleware/introspection.go:14`).

**Swagger и тесты контракта.** В auth все девять `@Router` содержат префикс `/auth/v1` при `basePath: /auth/v1` (`auth/.../server.go:117-807`) — путь в UI удваивается; аннотации не обновлены после смены путей и кодов (signin объявлен как 201 и 401 — `:112-117`; `ErrorDTO` объявляет `error_message`). Область разбора swag — только каталог сервиса из-за `cd` в задачах (`taskfile.yml:161,168,175,182`); при `--parseDependency=false` внешние пакеты не загружаются, поэтому тип из toolkit с текущими флагами не виден. Охрана — `question/internal/port/http/tests/swagger_contract_test.go`: пути в спецификации равны `Routes()` (строки 32, 46) и регенерация задач question байт-в-байт (`TestSwagGenTasksReproduceCommittedSpecs`, `:150-182`; без `swag` в `PATH` пропускается, поэтому в CI не работает). Auth и reporting не покрыты. Раздела `vars:` в `taskfile.yml` нет.

**Стенд.** В профиле `l2` notificationhub живой, секреты реальные (`docker-compose.yml:163-166`): каждое завершение сессии студента с ментором — реальная отправка.

## Goals / Non-Goals

**Goals:**

- Одна модель ошибок на транспорт HTTP: единый envelope, один механизм перевода ошибки в ответ, одни пары «ошибка → код» и один открытый текст на код во всех сервисах.
- Коды ответа соответствуют смыслу; имена полей и путь групп ментора едины.
- Спецификации OpenAPI описывают те пути, коды и тела, которые сервисы реально отдают, и пересобираются без диффа закреплённой версией генератора.

**Non-Goals** (закреплено за другими частями плана; номера задач здесь и ниже — исходного перечня `unify-contracts`):

- Часть 2 — обмен с сервисом авторизации: gRPC auth, клиент toolkit, дельты `auth-grpc-contract` и `report-delivery` (задачи 1.3–1.4, 5.1–5.4 исходного перечня).
- Часть 3 — сообщения между сервисами и `SessionResult` домена, включая требование «Форма результата сессии в HTTP»: часть 1 форму ответа не меняет (задачи 1.5–1.6, 6.1–6.8, 8.2, 8.6).
- Часть 4 — проверка документации в CI: job `contracts`, `task contracts:check`, закрепление `protoc` и плагинов, правка `AGENTS.md`, удаление устаревших копий swagger (задачи 8.3, 8.7).
- Версионирование HTTP (`/v2`), обратная совместимость; полная актуализация документации (`rewrite-docs`) — обновляются только утверждения, которые change делает ложными (D9).
- Дефекты вне спеки change — эпик багов `study_platform-50a` (решение владельца 2026-12-23), отдельными PR: паника `StoreUser` при недоступной БД (`auth/internal/adapter/storage/postgres/storage.go:245-254`, `study_platform-3z8`); конструктор клиента toolkit (`study_platform-ao3`, `study_platform-rw2`) — клиент относится к части 2. Поглощённый изменением дефект закрывает тестировщик со ссылкой на PR: пункт 1 `study_platform-e72` — опечатка в тексте `ErrUnprocessableEntity`.
- Перебор имён пользователей по времени ответа signin: неизвестное имя возвращается без сравнения хэша, неверный пароль — с ним (`signin_command.go:51-72`). Единый код 401 (D1, пункт 7) закрывает перебор по коду и телу ответа, не по времени; холостое сравнение хэша — `complete-authorization` (kkk.4).

## Решения владельца, действующие в части

| № | Вопрос | Решение | Где в дизайне |
|---|---|---|---|
| — | Словарь ошибок (2026-12-23, при чтении спеки; заменяет З4 исходного дизайна, снимает исключение из правила импортов) | Общий словарь в toolkit допустим только если `entities` и `cases` его не импортируют — выбирается вариант Б: словарь остаётся в `entities` сервисов; в toolkit — только механизм (тип таблицы, поиск, запись ответа) и ответы самого порта и middleware (401, 403 от проверки токена, 404 и 405 от роутера); таблица «ошибка → код» — один раз на сервис в слое портов; правила импортов в `AGENTS.md` и depguard не меняются. Публичные тексты `err_msg` — транспортный словарь toolkit «код → текст»; строка таблицы задаёт свой текст при необходимости. | D1 (1–3, 9), «Слои, домен и ошибки», «Швы для тестов», D9 (ADR) |
| З1 | Код отказа signin при неверных учётных данных | **А** — неизвестный пользователь и неверный пароль получают один код 401 с одинаковым телом. Сегодня 404 и 500; разница ответов позволяет проверять существование имён. Альтернативы: **Б** — оба случая 400; **В** — оставить как есть. | D1 (пункты 3, 7), «Слои, домен и ошибки», «Контрактный диф для фронтенда» |
| З2 | Объём переименования в `username` | **А** — переименовать и то, что выпало из спеки: `students[].name → username` (`GET /auth/v1/groups`, `GET /auth/v1/mentor-groups`), `linked_id → mentor_id` (`PUT /auth/v1/add-group`, `GET /auth/v1/groups`). Альтернатива: **Б** — только четыре DTO из спеки. | D7, «Контрактный диф для фронтенда» |
| З3 | Форма результата сессии в HTTP | **А** — публичный ответ прежний: `is_success` и `grade` вычисляются из `Status`/`Score`. Относится к части 3 (меняется домен); часть 1 ответ не трогает. | Non-Goals |
| З6 | Ответы роутера на неизвестный путь и неверный метод | **А** — в `toolkit/pkg/port/http` обработчики `NotFound`/`MethodNotAllowed` пишут тело единой формы. Альтернатива: **Б** — не делать, сообщить фронту. | D1 (пункты 3, 8), «Слои, домен и ошибки», «Контрактный диф для фронтенда» |
| З7 | Старые поля `login`/`name` в запросе | **А** — игнорировать (как делает стандартный декодер), сценарий в спеке записан точно. Альтернатива: **Б** — отклонять любое неизвестное поле с 400 (строгий контракт, но 400 на любом лишнем поле у всех клиентов). | D7, «Контрактный диф для фронтенда», «Выкладка» |
| — | Замечания вне спеки (2026-12-23) | В эпик багов `study_platform-50a`, в change не включать. | Non-Goals |

З1, З2, З3, З6, З7 подтверждены владельцем 2026-12-23 (ответ «по всем рекомендациям»).

**Утверждение спеки (гейт владельца):** ______

## Decisions

### D1: HTTP envelope — механизм в toolkit, таблицы в сервисах

**1. Механизм.** `httpx.WriteError(w, status, msg)` остаётся единственной функцией записи тела. В `toolkit/pkg/httpx` добавляются: `ErrorStatus{Err error; Status int}` — строка таблицы «sentinel-ошибка сервиса → код»; `StatusMap []ErrorStatus` — таблица, упорядоченный список, а не map: если ошибка совпадает с несколькими строками (`errors.Is` истинен для каждой), ответ определяется первой строкой и не зависит от порядка обхода; `Error(w, err, m StatusMap)` — идёт по строкам по порядку, берёт первую с `errors.Is(err, row.Err)` и пишет ответ, ошибка вне таблицы — 500; `WriteStatus(w, status)` — пишет тело с текстом словаря «код → текст». Middleware на таблицу не переводятся: доменных ошибок у них нет, тело они уже пишут через ту же функцию.

**2. Где живут ошибки и таблицы.** Sentinel-ошибки остаются в `entities/errors.go` сервисов — там, где объявлены сегодня; toolkit их не видит и не импортирует. Новая sentinel-ошибка одна — `ErrServiceUnavailable` в `reporting/internal/entities/errors.go` (D3); ещё одна правится на месте — опечатка в тексте `ErrUnprocessableEntity` в `question/internal/entities/errors.go:9`: `unprocessible entity` → `unprocessable entity` (пункт 1 `study_platform-e72`). Таблица «ошибка → код» объявляется один раз на сервис в слое портов — значение `httpx.StatusMap`, которое обработчики передают в `httpx.Error`; сервис перечисляет строки для своих sentinel-ошибок, в порядке таблицы требования «Единая таблица кодов ответов»:

- auth — в `auth/internal/port/http/public`: `ErrInvalidParam` → 400, `ErrInvalidPassword` → 401, `ErrForbidden` → 403, `ErrNotFound` → 404, `ErrAlreadyExists` → 409.
- question — в новом пакете `question/internal/port/http` (каталог над `public` и `private`; его импортируют оба порта): `ErrInvalidParam` → 400, `ErrForbidden` → 403, `ErrNotFound` → 404, `ErrInvalidState` → 409, `ErrUnprocessableEntity` → 422.
- reporting — в `reporting/internal/port/http/public`: `ErrInvalidParam` → 400, `ErrForbidden` → 403, `ErrNotFound` → 404, `ErrServiceUnavailable` → 503.

Вне таблиц: `ErrInternal`, `ErrReportingServiceStopped`, `accessor.ErrAssertion` (сегодня в question даёт 403 — недостижимо) — всё даёт 500. Строки `ErrUnauthorized` → 401 в таблицах сервисов нет: эту ошибку возвращает только интроспекция, и middleware сам отвечает 401; ни один обработчик её не получает. Против четырёх сегодняшних копий добавляются 409 по `ErrInvalidState`, 422, 503 и 403 в reporting.

**3. Тексты `err_msg`.** Публичные тексты — транспортный словарь toolkit: одна таблица «код → текст» в `httpx`, единственный источник текстов механизма; для ошибки из таблицы сервисов и для ответа роутера текст берётся из неё по коду. 400 — `invalid param`; 401 — `unauthorized`; 403 — `forbidden`; 404 — `not found`; 405 — `method not allowed`; 409 — `conflict`; 422 — `unprocessable entity`; 500 — `internal error` (всё вне таблицы); 503 — `service unavailable`. Тексты обёрток клиенту не уходят — сегодня в 4xx уходит вся цепочка, в 404 question — вместе с текстом драйвера БД. Цепочка остаётся в журнале и спане: обработчик логирует ошибку до вызова `httpx.Error`, как сегодня до `errProcessing`; `httpx` не логирует — у пакета нет зависимости от журнала. Собственный текст строки в части 1 не нужен ни одной строке: ни один сценарий не требует текста, отличного от текста кода, поэтому поле текста в `ErrorStatus` не вводится — добавляется вместе с первой строкой, которой он понадобится. Ответы middleware и `requireRights` не меняются: они уже пишут через `WriteError`, в том числе 401 с текстом `authorization header invalid` для отсутствующего или malformed-заголовка.

**4. 422.** Ответ без `question_id`: обработчик перестаёт переоборачивать ошибку `NewUserAnswer` в `ErrInvalidParam` (`question/internal/port/http/public/server.go:286-293`) — sentinel-ошибка `ErrUnprocessableEntity` (`question/internal/entities/user_answer.go:12`) доходит до таблицы. Тема без вопросов: в `CreateSession` после `GetQuestions` (`question/internal/cases/session_service_base.go:108-113`) пустой список возвращает `ErrUnprocessableEntity` до `SetQuestions` и `StoreSession`. При нескольких темах 422 возникает, только если вопросов нет ни по одной; частичный набор — как сегодня. Инвариант `SetQuestions` в `InitSessionState` (`init_session_state.go:33-35`) остаётся, но из `CreateSession` становится недостижимым.

**5. 409 при повторном завершении.** Нового кода в домене нет: `SetUserAnswer` в `CompletedSessionState` возвращает `ErrInvalidState` до изменения данных (`completed_session_state.go:52-54`), проверка владельца идёт раньше (`session_service_base.go:153-164`). Добавляется строка таблицы question.

**6. 403 в reporting.** `ErrForbidden` попадает в ответ через таблицу (сегодня ветки нет — `reporting/.../server.go:114-121`).

**7. Отказ signin.** `SignInCommand` возвращает `ErrInvalidPassword` и для неверного пароля (`signin_command.go:67-72`), и для неизвестного пользователя (`:51-57` — вместо пришедшего от хранилища `ErrNotFound`); строка таблицы auth даёт 401, а тело в обоих случаях одинаково по построению: одна строка → один код → один текст словаря; тексты обёрток остаются в журнале и могут различаться. Сваггер уже объявляет 401 (`server.go:115`). Ошибка хранилища, отличная от `ErrNotFound`, проходит как раньше — 500.

**8. Ответы роутера.** При сборке mux в `toolkit/pkg/port/http` (`http_port.go:78-89`) назначаются обработчики `NotFound` (404) и `MethodNotAllowed` (405); тело пишет `httpx.WriteStatus`. Сборка mux вынесена из `Start` в `handler()` — шов теста («Швы для тестов»). Снятый путь `GET /auth/v1/{user_id}/mentor-groups` получает отсюда JSON-тело.

**9. Что удаляется.** Четыре `errProcessing` (Context) и три `error_dto.go`. `.golangci.yml` и `AGENTS.md` не меняются.

Альтернативы. (а) Общий словарь `toolkit/pkg/apperr` с исключением в правиле импортов (З4-А исходного дизайна) — заменён решением владельца: словарь остаётся в сервисах, исключение не нужно. (б) Ключ таблицы — текст причины (`errors.Cause(err).Error()`) — отвергнут: строковое совпадение ломается молча (пример — опечатка в тексте `ErrUnprocessableEntity`) и даёт 500 вместо 422. (в) Метод `HTTPStatus() int` на ошибках — отвергнут: sentinel-ошибки объявлены в `entities`, слой не знает транспорт. (г) Оставить `errProcessing`, заменив запись тела на `WriteError`, — отвергнуто: спека требует единую функцию формирования тела, а таблица осталась бы в четырёх копиях с разными ветками. (д) Перевести middleware на таблицу — отвергнуто: им нечего мапить, правка ради одинакового результата. (е) Текст строки — текст самой sentinel-ошибки сервиса (`Err.Error()`), как в исходном дизайне, — заменён решением владельца о транспортном словаре: сервисные таблицы не несут строк, клиент видит один текст на код. (ж) Унифицировать тексты middleware по словарю (`authorization header invalid` → `unauthorized`) — не делается: ответы middleware часть 1 не меняет.

### D3: 202 для отчётов и 503 при переполнении очереди

- `GET /reporting/v1/passed-topics` отвечает 202 с пустым телом (сегодня 200 — `reporting/.../http/public/server.go:104`): отчёт асинхронный, 200 с пустым телом не сообщал, что отчёта ещё нет.
- 503: новая sentinel-ошибка `ErrServiceUnavailable` (текст — `service unavailable`); ветка `default` добавляется только в `select` метода `GetPassedTopicsByGroups` (`reporting/internal/cases/reporting_service.go:202-204`) — очередь задач заполнена, метод сразу возвращает `ErrServiceUnavailable`, строка таблицы reporting даёт 503. `DeliverySessionResult` остаётся блокирующим.
- 403 на маршруте — через таблицу D1.

Альтернативы. (а) 202 с идентификатором задачи в теле — отвергнуто: требования нет, способа узнать статус задачи тоже. (б) 503 после таймаута ожидания слота — отвергнуто: фиксированное ожидание ради отказа, который можно дать сразу. (в) `default` в обоих методах, включая NATS-потребителя, — отвергнуто: для потребителя блокировка — противодавление, а `Nak` без задержки при `MaxDeliver = -1` (`toolkit/nats/migrations/cmd/main.go:150,176`) дал бы горячий цикл досдач. (г) 429 вместо 503 — отвергнуто: 429 описывает лимит клиента, здесь перегрузка сервиса.

### D4: `mentor-groups` по субъекту токена

- Маршрут — `basePath + getMentorGroupsPath` (`auth/.../http/public/server.go:88`), право `mentor` остаётся.
- Обработчик: ментор — субъект токена (`accessor.Subject(ctx)`, уже читается — `:539`); удаляются проверка пустого `user_id` (`:530-536`) и сравнение с субъектом (`:540-547`); отсутствие claims в контексте → `ErrForbidden` — как сегодня, где отсутствие субъекта считалось несовпадением.
- Снятый путь `GET /auth/v1/{user_id}/mentor-groups`: 404 с телом от роутера (D1, пункт 8). Требование «Владелец запроса групп ментора» снимается (уже в дельте `auth-http-access`); L2-тест его сценария удаляется (`test/l2/auth_l2_test.go:140-169`).

Альтернативы. (а) Оставить путь с `{user_id}` и проверку принадлежности — отвергнуто: принцип ownership един для сервисов (субъект из токена, путь без идентификатора владельца — так же в question). (б) Брать ментора из параметра запроса — то же: идентификатор владельца снова приходит от клиента.

### D7: Именование DTO

| Было | Стало | Где |
|---|---|---|
| `login` | `username` | `SigninRequestDTO` (`auth/pkg/dto/signin_dto.go:4`); Go-поле и вызов команды (`auth/.../server.go:137`) |
| `name` (имя пользователя) | `username` | `AddUserDTO` (`auth/pkg/dto/add_user.go:5`), `UpdateUserDTO` (`update_user.go:4`), `UserDTO` (`user_dto.go:6`) |
| `students[].name` | `username` | `StudentDTO` (`auth/pkg/dto/group_dto.go:5`) — ответы `GET /auth/v1/groups` и `GET /auth/v1/mentor-groups`; это имя пользователя (колонка `auth.users.name`, `auth/internal/adapter/storage/postgres/storage.go:89,641`) |
| `linked_id` | `mentor_id` | `AddGroupRequestDTO` (`auth/pkg/dto/add_group.go:7`), `GroupDTO` (`group_dto.go:12`) — идентификатор ментора, который в gRPC уже назван `mentor_id` |
| `students_ids` | `student_ids` | `StudentsIDsDTO` (`question/pkg/dto/student_dto.go:8`), `StudentsIDs` (`toolkit/pkg/question/client/client.go:47-49`) — внутренний HTTP question ↔ reporting, меняется с двух сторон; требование — `QHA` «Идентификаторы студентов в запросе пройденных тем» |

Не переименовываются: `fullname` (неоднозначности нет), название группы (`GroupDTO.Name`), поле `id` в теле `dynamic-registration` (kkk.10). Signin отвечает 200 вместо 201 (`auth/.../server.go:173`): ресурс не создаётся.

**Старые поля в запросе.** Стандартный декодер неизвестные поля игнорирует; поведение фиксируется в спеке точно: запрос только со старым полем на `signin` и `add-user` даёт 400 (обязательное поле не заполнено), на `update-user`, где всё необязательно, — 200 без изменений.

### D8: Swagger — аннотации, область разбора, воспроизводимость

**1. Модель envelope в спецификациях.** Аннотации `@Failure` ссылаются на тип toolkit `httpx.ErrorResponse` — на сам envelope, а не на копию; сервисные `ErrorDTO` удаляются (D1, пункт 9). Ключ определения в спецификациях — `httpx.ErrorResponse` (сегодня `dto.ErrorDTO`).

**2. Область разбора — `--dir`.** С текущими флагами задач тип из toolkit не виден (Context). Задачи `swag_gen_*` запускаются из корня репозитория, без `cd`: `swag init -g ./internal/port/http/public/doc.go --dir ./<сервис>,./toolkit/pkg/httpx --output ./internal/port/http/public/ --outputTypes json --parseDependency=false --parseInternal=false --exclude <пути от корня>`. `-g` относится к первому каталогу `--dir` и не меняется. `--exclude` сравнивается с путём обхода точно, поэтому пути становятся относительно корня и с тем же префиксом `./`, что и `--dir`: `./question/internal/port/http/private`, `./question/internal/port/http/public`, `./auth/internal/adapter`. Последующие `mkdir` и `mv` задач уже относительны корня. Вид строки в taskfile сохраняется: `--output <каталог>` двумя словами — так её читает помощник теста.

**3. Посылки (эксперимент исходного дизайна, swag v1.16.4).** Текущими командами задач все четыре коммитнутые спецификации воспроизводятся байт-в-байт. Форма пункта 2 на тех же источниках выход не меняет; после правки аннотаций и удаления `error_dto.go` — в `definitions` `httpx.ErrorResponse` с полями `status_code`, `err_msg`, на него ссылаются все `@Failure`, выход совпадает между прогонами, маршруты не расширяются (public не содержит `/passed_topics`, private содержит только его). С текущими флагами swag падает в каждой спецификации: `cannot find type definition: httpx.ErrorResponse`. Атрибут `swagger:model` на типе toolkit не требуется. Комментарий над полем типа попадает в `description` свойства — косметика, решается при реализации.

**4. Аннотации auth.** Все девять `@Router` — без префикса `/auth/v1` (`@Router /signin [post]`), как в question. Иначе одно правило «спецификация = `Routes()`» на четыре спецификации не написать, а путь в UI удваивается.

**5. Коды в аннотациях — только достижимые** (по таблицам D1 и маршрутам). Набор меняется у пяти операций: `POST /signin` — 200, 400, 401, 500 (сегодня объявлены 201, 400, 401, 500); `GET /mentor-groups` — 200, 401, 403, 500 (снимается 400 — параметра пути больше нет); `POST /{session_id}/complete_session` — 200, 400, 401, 403, 404, 409, 422, 500; `POST /start_session` — 201, 400, 401, 403, 404, 422, 500; `GET /passed-topics` — 202, 401, 403, 503, 500. В остальных операциях набор не меняется; у операций question и reporting добавляется 401 от middleware, который сегодня не объявлен (кроме приватного порта question — на нём middleware нет). 500 остаётся объявленным у всех операций: любая из них отвечает им при сбое хранилища (сценарий «Хранилище недоступно»).

**6. Тесты контракта** (правит тестировщик — «Швы для тестов»). `TestSwagGenTasksReproduceCommittedSpecs` запускает swag из корня и охватывает четыре задачи. Равенство «спецификация = `Routes()`» распространяется на auth и reporting — оно возможно только после пункта 4.

**7. Версия `swag`.** `swag` v1.16.4 — версией сделаны коммитнутые спецификации (`swagger_contract_test.go:149`) — объявляется один раз, в новом разделе `vars:` файла `taskfile.yml`. Задача `contracts:tools` ставит генератор командой `go install …@<версия из taskfile>`; в части 1 она ставит только `swag`. `protoc`, оба плагина, задача `contracts:check` и job CI — часть 4 (D6 исходного дизайна); до её появления расхождение ловится локально: `task swag_gen` без диффа и тесты пункта 6 при установленном `swag`.

Альтернативы. (а) Doc-only тип ошибки в каждом `pkg/dto` для аннотаций — не понадобился: с ним формулировку спеки «сервисы SHALL НЕ определять собственные DTO ошибок» пришлось бы сузить до тела ответа. Остаётся запасным на случай, если форма `--dir` в CI поведёт себя иначе, чем локально (версия swag та же). (б) `--parseDependency` вместо `--dir` — тип находится, но swag переименовывает все определения сервиса по полному пути импорта (`dto.AddUserDTO` → `github_com_parta4ok_kvs_auth_pkg_dto.AddUserDTO`), то есть меняются все `$ref` спецификаций; на спецификации auth ≈330 мс против ≈40 мс. Отвергнуто. (в) `swag@latest` — отвергнуто: выход зависит от версии, воспроизводимости нет.

### D9: Документация и ADR

- `docs/auth/docs.md`: signin `{username, password}` вместо `{login, …}` (`:253`); ответ входа — `200 OK {token}` вместо `201 Created {token}` (`:280`); отказ входа на диаграмме — один исход 401 вместо «user not found» (`:261`); `GET /auth/v1/mentor-groups` без `{user_id}` и без проверки совпадения с субъектом (`:505`); `add-group` с `mentor_id` вместо `linked_id` (`:435`). Строка `GetLinkedUsers` (`:509`) — часть 2.
- `question/docs/API.md`: тело ошибки `{"status_code","err_msg"}` вместо `error_message` (`:187-188`, `:244-245`); ссылка на спецификацию (`:281`) → `../api/http/v1/question/public/swagger.json` — та же битая ссылка, что `question/docs/README.md:17` (её правит часть 4 вместе с удалением устаревших копий).
- `question/docs/DEVELOPMENT.md:22`, `question/docs/DEPLOYMENT.md:25`: `swag@latest` заменяется установкой закреплённой версии задачей `contracts:tools`.
- `docs/adr/service-health.md:147`: будущее время заменяется настоящим — тела порта состояния остаются вне единого envelope.
- `docs/adr/http-error-responses.md` (новый): контекст, решение, последствия — словарь ошибок остаётся в сервисах, в toolkit — механизм и транспортный словарь текстов (D1). Решение уровня системы, которому обязаны следовать новые сервисы и changes (где объявлять sentinel-ошибку и строку таблицы); каталог `docs/adr` существует (`service-health.md`).

Перекрёстные ссылки на соседние changes (правки в них — вне этого change): `complete-authorization/tasks.md:20,23` — новая sentinel-ошибка записывается как `ErrUnprocessableEntity` (сейчас с опечаткой); она подключается строкой таблицы question.

## Контрактный диф для фронтенда

Раздел передаётся фронтенду как есть.

| Метод и путь | Было | Станет |
|---|---|---|
| `POST /auth/v1/signin` — запрос | `{"login": "…", "password": "…"}` | `{"username": "…", "password": "…"}` |
| `POST /auth/v1/signin` — успех | 201, тело `{"token": "…"}` | 200, тело то же |
| `POST /auth/v1/signin` — отказ | неизвестный пользователь — 404, неверный пароль — 500 | 401 в обоих случаях, тело одинаковое |
| `PUT /auth/v1/add-user` — запрос; `PATCH /auth/v1/update-user/{user_id}` — запрос (необязательное) | `"name"` | `"username"` |
| `GET /auth/v1/users` — элементы | `"id"`, `"name"`, `"fullname"`, `"rights"`, `"contacts"`, `"group_id"` | `"name"` → `"username"`, остальное то же |
| `GET /auth/v1/groups`, `GET /auth/v1/mentor-groups` — `students[]` | `"name"` | `"username"` |
| `PUT /auth/v1/add-group` — запрос; `GET /auth/v1/groups` — ответ | `"linked_id"` | `"mentor_id"` |
| Группы ментора | `GET /auth/v1/{user_id}/mentor-groups`; 403, если `user_id` ≠ субъекту токена | `GET /auth/v1/mentor-groups` — группы владельца токена; 403 только без права `mentor`. Старый путь → 404: тело `{"status_code": 404, "err_msg": "not found"}` |
| `POST /kvs/v1/{session_id}/complete_session` — сессия уже завершена | 500 | 409, данные сессии не меняются |
| `POST /kvs/v1/{session_id}/complete_session` — элемент `user_answers` без `question_id` | 400 | 422, сессия остаётся активной |
| `POST /kvs/v1/start_session` — по теме нет вопросов | 400 | 422 |
| `GET /reporting/v1/passed-topics` | 200, пустое тело | 202, пустое тело; 503 с телом `{"status_code": 503, "err_msg": "service unavailable"}`, если очередь отчётов заполнена (повторить позже) |
| Тело ошибки от обработчика — auth, question, reporting | `{"status_code": N, "error_message": "…"}`; ключ мог отсутствовать; текст — вся цепочка обёрток | `{"status_code": N, "err_msg": "…"}`; ключ всегда есть; текст — открытый текст кода ответа, одинаковый у всех сервисов: 400 — `invalid param`, 401 — `unauthorized`, 403 — `forbidden`, 404 — `not found`, 409 — `conflict`, 422 — `unprocessable entity`, 500 — `internal error`; без внутреннего контекста. Ошибки от проверки токена и прав уже шли в этой форме, их тексты не меняются |
| Неизвестный путь; неверный метод — все публичные HTTP-порты | текст `404 page not found`; 405 с пустым телом | 404 и 405 с телом `{"status_code": N, "err_msg": "…"}` |
| Старые поля `login`/`name` в запросе | — | игнорируются (D7) |

**Не меняется.** `DELETE /auth/v1/delete-user/{user_id}` (204); `PUT /auth/v1/add-group` (201, `{"group_id"}`); `POST /auth/v1/dynamic-registration` (200); `GET /kvs/v1/topics`; `POST /kvs/v1/start_session` (201); `GET /kvs/v1/completed_sessions`; результат сессии в `complete_session` и `completed_sessions` (`is_success`, `grade` — те же строки `"75.00 percents"`, `"session expired"`); заголовок `Authorization: Bearer <token>`; коды 400 (битый JSON, пустые обязательные поля), 401, 403 (лимит сессий, чужая сессия, нет права), 404 (тема, сессия, пользователь), 409 (занятое имя на `add-user` и `dynamic-registration`).

**Обновлённые спецификации.** `api/http/v1/auth/swagger.json`, `api/http/v1/question/public/swagger.json`, `api/http/v1/reporting/public/swagger.json` — после регенерации; модель тела ошибки в них — `httpx.ErrorResponse` со свойствами `status_code`, `err_msg`. **Внутреннее (фронту не нужно):** `POST /kvs/v1/passed_topics` (reporting → question) — ключ тела `students_ids` → `student_ids`.

## Слои, домен и ошибки

**Границы слоёв.** Направление зависимостей не меняется: `entities` ← `cases` ← `ports` / `adapters`; wiring — в `pkg/application`; `entities` и `cases` не знают toolkit — исключений нет. Меняются: `toolkit/pkg/httpx` (`ErrorStatus`, `StatusMap`, `Error`, `WriteStatus`, словарь «код → текст»; без новых импортов); `toolkit/pkg/port/http` (`NotFound`/`MethodNotAllowed` через `httpx.WriteStatus`, сборка mux вынесена из `Start` в `handler()`; без новых); `toolkit/pkg/question/client` (поле `student_ids`); `auth/internal/port/http/public` и `reporting/internal/port/http/public` (таблица сервиса, `httpx.Error` вместо `errProcessing`; у auth — маршрут `mentor-groups` и переименования DTO, у reporting — 202); новый `question/internal/port/http` (таблица сервиса question) и его импортёры `question/internal/port/http/public`, `private` (`httpx.Error` вместо `errProcessing`; в public — переименование `StudentsIDsDTO`) — все импортируют `toolkit/pkg/httpx`; `cases` auth, question, reporting (ветка `SignInCommand`; 422 в `CreateSession`; `default` в `GetPassedTopicsByGroups`; без новых импортов); `entities` question и reporting (исправленный текст `ErrUnprocessableEntity`; новая `ErrServiceUnavailable`; без новых); `*/pkg/dto` (удаляются `error_dto.go` ×3; переименования D7). Не меняются: `toolkit/pkg/middleware` (вызовы `WriteError` и тексты — как сегодня), `toolkit/pkg/accessor`, `pkg/application` всех сервисов (передают те же адаптеры). Обобщения для двух и более сервисов — механизм ошибок и словарь текстов — живут в `toolkit`.

**Доменная модель.** Машина состояний сессии, команды auth и очередь reporting не меняют ролей; меняются правила, по которым они отвергают.

- **question, `Session` (машина состояний).** Состояния и переходы прежние. `SetUserAnswer` в `CompletedSessionState` по-прежнему возвращает `ErrInvalidState` до изменения данных — теперь это 409, а не 500.
- **question, `CreateSession`.** Новое правило: сессия не создаётся без вопросов — `ErrUnprocessableEntity` до сохранения; при нескольких темах достаточно вопросов хотя бы по одной. Инвариант `SetQuestions` в `InitSessionState` остаётся, но из `CreateSession` становится недостижимым.
- **question, `UserAnswer`.** `NewUserAnswer` без `question_id` возвращает `ErrUnprocessableEntity` (как сегодня); ошибка доходит до транспорта без переоборачивания.
- **reporting, `ReportingService`.** Переполнение очереди в `GetPassedTopicsByGroups` — явный отказ `ErrServiceUnavailable`; `DeliverySessionResult` остаётся блокирующим — для NATS-потребителя это противодавление. Инвариант «операции после `Stop` возвращают ошибку» не меняется.
- **auth, `SignInCommand`.** Неизвестный пользователь и неверный пароль — один исход `ErrInvalidPassword`: команда не сообщает, существует ли имя. **`GetMentorGroupsCommand`.** Домен не меняется: единственный вход — субъект токена, проверка принадлежности уходит из порта вместе с параметром пути.

**Модель ошибок.** Новая sentinel-ошибка — `ErrServiceUnavailable` в `reporting/internal/entities/errors.go` (D3). Все обёртки — `github.com/pkg/errors` с сохранением цепочки; тексты обёрток HTTP наружу не отдаются: клиент получает открытый текст кода ответа, цепочка остаётся в журнале и спане сервиса. По слоям: `httpx` — строка таблицы сервиса → код строки и текст словаря; всё прочее (`ErrInternal`, `ErrReportingServiceStopped`, `accessor.ErrAssertion`, незнакомая ошибка) → 500, `internal error`. `port/http` — неизвестный путь и неверный метод → 404 / 405 через `WriteStatus`. Middleware и `requireRights` — `middleware.ErrUnauthorized` и отказ в праве → 401 / 403 / 500 через `WriteError`, тексты как сегодня. question `cases` — `ErrUnprocessableEntity` из `CreateSession` без вопросов → 422; question `entities` — `ErrInvalidState` из повторного `SetUserAnswer` → 409, `ErrUnprocessableEntity` из `NewUserAnswer` без `question_id` → 422. reporting `entities` (возвращает `cases`) — `ErrServiceUnavailable` при заполненной очереди → 503. auth `cases` — `ErrInvalidPassword` при неизвестном пользоватиле и неверном пароле → 401.

## Швы для тестов

Существующие сигнатуры не меняются, если не указано иное. Скелет с `panic("not implemented")` нужен для новых сигнатур: `httpx.Error`, `httpx.WriteStatus`, `handler()` в `toolkit/pkg/port/http`. Объявления `ErrorStatus`, `StatusMap` и `ErrServiceUnavailable` логики не содержат — тестировщик вносит их вместе со скелетом `httpx.Error` (задача 1.1). Скелеты вносит тестировщик вместе с тестами; остаточные ловит гейт оркестратора (`grep`).

| Что | Шов | Наблюдаемое |
|---|---|---|
| `httpx` — изолированно, без инфраструктуры | `httptest.NewRecorder`; тест объявляет свои sentinel-ошибки и таблицу со всеми кодами словаря | каждая строка → свой код и текст словаря для него, тело `{"status_code", "err_msg"}`, `Content-Type: application/json`; на ошибке, завёрнутой через `pkg/errors`, `err_msg` — текст словаря без текста обёртки; ошибка, совпадающая с двумя строками, → первая строка; незнакомая ошибка → 500 и `internal error`; `WriteStatus` — каждый код словаря; `WriteError` с пустым текстом → ключ `err_msg` присутствует с пустым значением |
| Роутер (тестов нет) | внутренний тест пакета `toolkit/pkg/port/http`: `handler()` — собранный mux (по образцу `handler()` в `toolkit/pkg/port/health`; сборка вынесена из `Start`); запрос по несуществующему пути и запрос с неверным методом | 404 и 405 с телом `{"status_code": N, "err_msg": "not found" / "method not allowed"}` и `Content-Type: application/json` |
| `requireRights` (тестов нет; характеристический — зелёный до и после) | внутренний тест пакета `toolkit/pkg/port/http`: `p.requireRights([]string{…})` + запрос с claims без права и без claims | 403 и 500 с `err_msg`; обработчик не вызан |
| Обработчики auth | стиль `auth/internal/port/http/public/server_test.go:20-112` (chi + `httptest` + claims в контексте + gomock) | signin → 200 и `token`; отказ → 401 с одинаковым телом в обоих случаях, сбой хранилища → 500; mentor-groups по субъекту, без claims → 403, ментор без групп → 200 и `[]`; каждая строка таблицы auth → свой код и текст словаря; `username` в запросах и ответах, `students[].username` и `mentor_id`; запрос только со старым полем — 400 на signin и add-user, 200 без изменений на update-user |
| `SignInCommand` | `auth/internal/cases/command/signin_command_test.go` | неизвестный пользователь → `ErrInvalidPassword` |
| Обработчики question public и private, reporting (тестов нет) | то же; мок `Service` возвращает sentinel-ошибку | 409 по `ErrInvalidState`; 422 по ответу без `question_id` без вызова сервиса; каждая строка таблицы сервиса → свой код и текст словаря; ошибка вне таблицы → 500 с `internal error`; 202 с пустым телом; 503 с `err_msg` — `service unavailable`; 403 |
| `cases` question | `question/internal/cases/session_service_base_test.go`: storage-мок возвращает `[]`; вопросы есть по одной из тем; `CompleteSession` для чужой завершённой сессии | `ErrUnprocessableEntity`, `StoreSession` не вызан; сессия из имеющихся вопросов создаётся; `ErrForbidden` |
| `student_ids` — `QHA` «Запрос пройденных тем по идентификаторам» (тестов нет) | приватный обработчик `/passed_topics`; клиент `toolkit/pkg/question/client` — `httptest.Server` ловит тело запроса | ключ тела — `student_ids`; сервис вызван с идентификаторами |
| Переполнение очереди — `RHA` «Очередь переполнена» | `cases.NewReportingService(…, workersLimit 1, queueLimit 1, …)`; мок `AuthClient.GetMentorGroups` перед блокировкой закрывает канал `started` и ждёт `release`; вызов 1 → ожидание `started` → вызовы 2 и 3 | первый и второй — `nil`, третий — `ErrServiceUnavailable`; после закрытия `release` отправлены два отчёта. Детерминировано: сигнал `started` означает, что воркер взял первую задачу и вошёл в `GetMentorGroups` (`reporting/internal/cases/reporting_service.go:120-128`), буфер свободен для второй; без сигнала вторая задача могла попасть в занятый буфер и сразу в `default` — мнимый 503 |

**L2 (`KVS_TEST_L2`)** — на стенде профиля `l2`; notificationhub живой, поэтому новые сценарии строятся на студентах **без группы** — получателя нет, отчёт не формируется, побочных отправок нет. На стенде: signin → 200 и токен (ассерт в `getJwt`); `username` в signin, add-user, update-user, users (помощники уже шлют эти имена — правит тестировщик, `test/l2/question_l2_test.go:520,548,1080,1564,1570`; негатив: signin с `login` → 400); mentor-groups без параметра и старый путь → 404 (`test/l2/auth_l2_test.go:171-198`, `test/l2/question_l2_test.go:1524-1620`; `auth_l2_test.go:140-169` удаляется — сценарий снят); повторное завершение → 409, данные не меняются (завершить (200) → повторно (409, `err_msg`) → `/completed_sessions`: одна сессия, тот же результат; существующий `TestCompleteSessionTwiceFailure` (`question_l2_test.go:206`) повторного завершения не проверяет, несмотря на имя); passed-topics → 202, тело пустое (`question_l2_test.go:1711`); тело любой ошибки содержит `err_msg` (401 без токена на трёх сервисах; 400 на битом JSON; 403 без права); ответ без `question_id` → 422, сессия остаётся активной (затем корректное завершение → 200).

Не на стенде — изолированно: тема без вопросов → 422 (в сидах у всех трёх тем по 30 вопросов, `question/deploy/migrations/postgres/1750010158_base_questions.up.sql`); очередь переполнена → 503 (нужно больше 105 незавершённых задач при остановленном auth — зависит от времени, останавливает контейнер).

## Порядок реализации и паттерны

Каждая группа — tests → impl: тестировщик пишет тесты по швам и скелеты (красные), разработчик реализует по этому дизайну (зелёные). На границе задачи — зелёные `go build ./...`, `go vet ./...`, unit-тесты, `task lint`; одно ожидаемое исключение — шаги тестировщика (красный). Нумерация задач — по `tasks.md`.

Порядок 1 → 2 → 3 → 4 → 5 → 6 → 7: **1. Toolkit** (1.1–1.2: `httpx`, роутер) → **2. auth HTTP** (2.1–2.2 signin и таблица, 2.3–2.4 mentor-groups, 2.5–2.6 переименования) → **3. question HTTP** (3.1–3.2 public и private, 409, 422; 3.3–3.4 `student_ids`) → **4. reporting HTTP** (4.1–4.2: 202, 503, 403) → **5. Swagger** (5.1–5.3) → **6. Документация** (6.1–6.5) → **7. Проверка** (7.1–7.3).

- HTTP-коды зависят от механизма `httpx`, поэтому группа 1 первая; группы 2–4 зависят только от неё и не зависят друг от друга.
- Swagger (5) после всех кодовых групп: аннотации пишутся один раз по конечным путям, кодам и DTO. Документация (6) — после перегенерации: примеры сверяются со спецификациями. Проверка (7) — после 5–6.
- Между группами сервисы согласованы: после группы 1 механизмом ещё никто не пользуется, роутер уже отвечает телом; `student_ids` меняется с двух сторон в одной паре задач (3.3–3.4). L2 выполняется в группе 7.
- Правки `taskfile.yml` (область разбора swag, версия и установка генератора) идут отдельными коммитами и не смешиваются с бизнес-изменениями (правило Style в `AGENTS.md`).

**Паттерны.** Новых паттернов нет — одобрение владельца не требуется; `httpx.Error` с таблицей-аргументом — обычная функция со значением-списком, паттерна не образует. options не применяется (конструкторы портов и клиента не меняются); command и factory — auth: `CommandFactory` и команды, роли прежние, меняется одна ветка `SignInCommand`; state — question: машина состояний сессии не меняется; chain of responsibility не затрагивается.

## Risks / Trade-offs

- **Синхронный релиз с фронтом** → до готовности фронта main несовместим со старым фронтом; принято владельцем. Состав изменений — «Контрактный диф для фронтенда», порядок — «Выкладка».
- **Тексты обёрток не уходят клиенту** → фронт различает отказы по коду и открытому тексту кода, а не по внутреннему контексту обёрток; цепочка остаётся в журнале и спане сервиса. Скрытие существования пользователя (D1, пункт 7) выполнено по построению: тело 401 одинаково при любых текстах обёрток.
- **Один текст на код — следствие решения владельца о транспортном словаре** → клиент больше не видит текстов sentinel-ошибок: отказ входа — `unauthorized` (не `invalid password`), 409 — `conflict` (не `already exists` / `invalid state`). Фронт различает случаи по коду и эндпоинту; полный список открытых текстов — D1, пункт 3.
- **Signin: 401 в обоих случаях отказа** → фронт теряет различие «нет пользователя» и «неверный пароль» намеренно: закрывается проверка существования имён.
- **`DeliverySessionResult` блокируется при переполнении очереди** → осознанно: противодавление для NATS-потребителя вместо горячего цикла досдач; 503 — только у HTTP.
- **Часть сценариев на стенде не воспроизводится** (тема без вопросов, переполнение очереди) → проверяются изолированно («Швы для тестов»); в bd записывается, какие сценарии проверены не на стенде.
- **L2 шлёт реальные письма** → новые сценарии строятся на студентах без группы: получателя нет, отчёт не формируется.
- **Выход генератора зависит от версии инструмента** → `swag` закреплён в taskfile и ставится одной задачей; проверка расхождения в CI — часть 4, до её появления расхождение ловится локально (`task swag_gen` без диффа, тесты контракта при установленном `swag`).

## Выкладка

- **HTTP — в любой момент, фронт обновляется одновременно.** Путь `GET /auth/v1/{user_id}/mentor-groups` перестаёт существовать (404); фронт переходит на `GET /auth/v1/mentor-groups` в том же релизе. Старые поля `login`/`name` в запросе игнорируются (D7).
- **Три сервиса — одним релизом.** Миграций БД и стримов нет. Ключ `students_ids` → `student_ids` меняется с двух сторон внутреннего HTTP question ↔ reporting: при смешанных версиях отчёт по пройденным темам строится по пустому списку студентов. Поэтому auth, question и reporting выкладываются вместе; notificationhub часть 1 не затрагивает.
- **Откат** — revert и повторная выкладка прежних образов трёх сервисов вместе с прежней версией фронта; условий частей 2 и 3 (пустые outbox и стримы) часть 1 не требует.
- **Для разработчика** меняется установка генератора спецификаций: `task contracts:tools` ставит закреплённую версию `swag`.

## Трассировка

Сокращения: `AHA` — `specs/auth-http-access/spec.md`, `QHA` — `specs/question-http-access/spec.md`, `RHA` — `specs/reporting-http-access/spec.md`, `PR` — `proposal.md`. Названия требований и сценариев — как в дельтах; все перечисленные требования и сценарии в дельтах есть. Нумерация задач — по `tasks.md`.

| Требование / сценарий | Решение | Группа; задачи |
|---|---|---|
| `AHA` «Единообразное тело ошибки»: «Ошибка аутентификации с JSON-телом», «Ошибка валидации в обработчике», «Пустой текст ошибки»; `QHA` — то же требование: «Ошибка валидации в обработчике», «Хранилище недоступно»; `RHA` — то же требование: «Ошибка без права», «Обработчик без субъекта токена» | D1 (1, 3, 9) | 1 (механизм); 1.1–1.2, затем 2–4: 2.1–2.2, 3.1–3.2, 4.1–4.2 |
| `AHA` «Единая таблица кодов ответов»: «Код по строке таблицы», «Ошибка вне таблицы» | D1 (1–3) | 1 (механизм); 1.1–1.2; таблицы сервисов — 2–4: 2.1–2.2, 3.1–3.2, 4.1–4.2 |
| `AHA` «Публичные маршруты»: «Вход без токена» (200), «Публичный путь не требует токена» (без изменений — существующий L2 `TestDynamicRegistration`); «Отказ signin»: «Неизвестный пользователь», «Неверный пароль», «Сбой хранилища при входе» | D7; D1 (7) | 2; 2.1–2.2 |
| `AHA` «Авторизация по правам на маршрутах»: «Студент вызывает админ-эндпоинт» (middleware без изменений), «Ментор запрашивает свои группы», «Группы ментора без claims»; «Пустой список групп не является ошибкой»: «Ментор без групп»; REMOVED «Владелец запроса групп ментора» | D1 (1), D4 | 2; 2.1 (`requireRights`), 2.3–2.4 |
| `AHA` «Именование полей пользователей»: «Вход и создание пользователя используют одно имя поля», «Обновление имени пользователя», «Список пользователей», «Имя студента в группах», «Идентификатор ментора»; «Старые поля в запросе»: «Запрос только со старым полем на входе», «Запрос только со старым полем при создании пользователя», «Запрос только со старым полем при обновлении» | D7 | 2; 2.5–2.6 |
| `AHA` «Ответы роутера»: «Неизвестный путь», «Неверный метод» | D1 (8) | 1; 1.1–1.2; «Неизвестный путь» на стенде — 2 (2.3) |
| `QHA` «Повторное завершение сессии»: «Завершение завершённой сессии», «Чужая завершённая сессия»; «Обрабатываемая ошибка содержимого»: «Ответ без идентификатора вопроса», «Тема без вопросов», «Вопросы есть не по всем темам» | D1 (4–5) | 3; 3.1–3.2 |
| `QHA` «Идентификаторы студентов в запросе пройденных тем»: «Запрос пройденных тем по идентификаторам» | D7 | 3; 3.3–3.4 |
| `RHA` «Отчёты ментора по субъекту токена»: «Ментор получает свои отчёты», «Отчёты без права недоступны», «Очередь переполнена» | D3, D1 | 4; 4.1–4.2 |
| `PR`: swagger и закрепление версии генератора | D8 | 5; 5.1–5.3 |
| `PR`: документация и ADR | D9 | 6; 6.1–6.5 |

Вне спеки — пункт tooling (версия и установка `swag`): его трассировка идёт к брифу `study_platform-fz5` (план разделения, часть 1) и `PR`; прецедент — `refactor-foundation`. Проверка сценариев на стенде и вне стенда — группа 7 (7.1–7.3). Решение владельца о словаре ошибок — ADR в задаче 6.3.
