# Proposal: unify-http-errors

Часть 1 из четырёх, на которые владелец разделил `study_platform-kkk.3` (план — `openspec/changes/unify-contracts/SPLIT-PLAN.md` на ветке `user/nvmaslenko/kkk.3`, утверждён 2026-12-23). Исходный дизайн на все части — `openspec/changes/unify-contracts/design.md` той же ветки; здесь переиспользуются формулировки, прошедшие критику.

## Why

Контракты HTTP разъехались. Тело ошибки пишут в двух формах внутри одного ответа: middleware — `err_msg`, обработчики — `error_message`, причём ключ исчезает при пустом тексте, а наружу уходят тексты обёрток — в 404 и 500 вместе с текстом драйвера БД. Коды не соответствуют смыслу: вход в систему — 201, неверный пароль — 500, повторное завершение сессии — 500, отчёт ставится в очередь с 200 и пустым телом, а при переполнении очереди запрос блокируется. Имена полей различаются (`login`/`name`, `linked_id`), путь групп ментора требует идентификатор пользователя, неизвестный путь отвечает простым текстом. Спецификации OpenAPI не пересобирались после смены путей и обещают коды, которых нет в коде. Владелец проекта одобрил синхронные breaking-изменения HTTP с координацией фронтенда.

## What Changes

- HTTP (**BREAKING**): единое тело ошибки `{"status_code", "err_msg"}` во всех сервисах — от обработчиков, middleware и роутера. Тело пишет одна функция toolkit; код ответа определяется таблицей сервиса «ошибка → код» с одинаковыми строками у всех сервисов, текст — словарём toolkit «код → текст»; тексты обёрток наружу не уходят. Коды: `POST /auth/v1/signin` → 200 и единый код 401 при неверных учётных данных, повторное завершение сессии → 409, неверная структура ответа и тема без вопросов → 422, `GET /reporting/v1/passed-topics` → 202 либо 503 при переполнении очереди отчётов, неизвестный путь и неверный метод → 404 и 405 с тем же телом.
- Имена (**BREAKING**): `login` и `name` → `username`, включая `students[].name` в ответах групп; `linked_id` → `mentor_id`; `GET /auth/v1/mentor-groups` — субъект из токена, без `{user_id}`. Во внутреннем запросе пройденных тем `students_ids` → `student_ids`.
- Swagger: аннотации приводятся к реальным путям, кодам и телу ошибки (тип из toolkit); четыре спецификации перегенерируются; версия `swag` закрепляется в taskfile и ставится одной задачей.
- Документация: ручная документация авторизации и API question, установка `swag` в документации question, ADR механизма ошибок HTTP.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

- `auth-http-access`: единое тело ошибки и таблица кодов ответов, 200 на signin и единый код 401 при отказе, путь `mentor-groups` без `{user_id}`, ответы роутера, именование полей, поведение со старыми полями; требование «Владелец запроса групп ментора» снимается.
- `question-http-access`: единое тело ошибки, 409 на повторное завершение, 422, ключ `student_ids` во внутреннем запросе пройденных тем.
- `reporting-http-access`: 202 вместо 200, 503 при переполнении очереди, единое тело ошибки и 403.

## Impact

- Контракты: `api/http/v1/auth/swagger.json`, `api/http/v1/question/public/swagger.json`, `api/http/v1/question/private/swagger.json`, `api/http/v1/reporting/public/swagger.json`.
- Toolkit: `toolkit/pkg/httpx` (тип строки таблицы, поиск по таблице и запись ответа, словарь «код → текст»), `toolkit/pkg/port/http` (404 и 405 роутера, тексты `requireRights` из словаря, сборка mux вынесена из `Start`), `toolkit/pkg/middleware` (тексты ответов — из словаря), новый `toolkit/pkg/port/http/swaggerassert` (общий помощник контрактных тестов), `toolkit/pkg/question/client` (поле `student_ids`).
- auth: HTTP-обработчики, команда signin, DTO. question: обработчики public и private, `InitSessionState.SetQuestions`, DTO, новый пакет `httperr` с таблицей сервиса. reporting: HTTP-обработчики, очередь задач.
- Tooling: `taskfile.yml` (область разбора swag, версия swag, задача установки), `question/internal/port/http/tests` (воспроизводимость четырёх спецификаций), контрактные тесты «спецификация = `Routes()`» в `auth/internal/port/http/public` и `reporting/internal/port/http/public`, `test/l2`.
- Документация: `docs/auth/docs.md`, `question/docs/API.md`, `question/docs/DEVELOPMENT.md`, `question/docs/DEPLOYMENT.md`, `docs/adr/service-health.md`; новый ADR — `docs/adr/http-error-responses.md`.
- Не меняются: правила импортов в `AGENTS.md` и depguard, `go.mod` (новых зависимостей нет), gRPC auth и клиент toolkit, события NATS, CI.
- Фронтенд (отдельный репозиторий): синхронное обновление под новый HTTP-контракт; состав изменений — раздел «Контрактный диф для фронтенда» в `design.md`.
