# Proposal: unify-auth-grpc

Часть 2 из четырёх, на которые владелец разделил `study_platform-kkk.3` (план — `openspec/changes/unify-contracts/SPLIT-PLAN.md` на ветке `user/nvmaslenko/kkk.3`, утверждён 2026-12-23; часть 1 — `unify-http-errors`, PR #116, архив — PR #117). Исходный дизайн на все части — `openspec/changes/unify-contracts/design.md` той же ветки; здесь переиспользуются формулировки, прошедшие критику.

## Why

Сервисы question и reporting общаются с сервисом авторизации по gRPC, и в одном контракте живут две модели ошибок: `Introspect` отвечает статус-кодами, остальные четыре RPC — полезной нагрузкой `Error{message}` с `nil`-ошибкой. Потребитель разбирает текст: непустое `Error.message` → `ErrInternal` (`reporting/internal/adapter/auth_service/auth.go:80-85,:127-133,:181-187,:219-225`), поэтому «не найдено» и сбой хранилища для reporting выглядят одинаково, а несуществующий студент завершается ошибкой задачи вместо штатного исхода «нет получателя». Имена в `auth.proto` не едины: поля ответов — в PascalCase (`Recipient`, `Student`, `User`, `Group`), сообщения-запросы названы по полю (`LinkedID`, `MentorID`), а не по RPC. Версии `protoc` и плагинов закреплены только в заголовках сгенерированных файлов. Потребители контракта — внутри монорепозитория; для фронтенда часть невидима.

## What Changes

- gRPC `auth.proto` (**BREAKING** между сервисами, фронтенд не затронут): ошибки всех RPC — статус-кодами (`InvalidArgument`, `NotFound`, `Internal`; `Introspect` уже отвечает так и не меняется); из ответов удаляется сообщение `Error`, номер и имя удалённого поля резервируются; поля ответов — в `snake_case`, сообщения-запросы — `<Rpc>Request` с полем-идентификатором, `Student.name` → `username`. Генераты перегенерируются.
- Клиент toolkit (`toolkit/pkg/auth/client`): переводит статус-коды четырёх RPC в собственные sentinel-ошибки пакета одной таблицей, текст статус-кода сохраняет в сообщении ошибки. `Introspect` и конструктор не меняются.
- Адаптер reporting (`reporting/internal/adapter/auth_service`): переводит ошибку клиента в sentinel-ошибку своего сервиса одной таблицей (`ErrNotFound`, `ErrInvalidParam`, `ErrInternal`) и перестаёт разбирать `Error.message`. Несуществующий студент становится терминальным исходом без отчёта — с предупреждением в журнале вместо ошибки задачи. Адаптер question не меняется: у него только `Introspect`.
- Генерация: версии `protoc`, `protoc-gen-go` и `protoc-gen-go-grpc` закрепляются в `taskfile.yml`; задача `contracts:tools` ставит все генераторы контрактов.
- Документация: `docs/auth/docs.md`, установка генераторов в документации question, ADR перевода ошибок gRPC.

## Capabilities

### New Capabilities

- `auth-grpc-contract`: контракт gRPC auth — статус-коды ошибок, именование сообщений и полей, перевод статус-кодов в ошибки сервиса клиентом toolkit и адаптером потребителя.

### Modified Capabilities

- `report-delivery`: отказ auth адаптер reporting получает как ошибку клиента toolkit и переводит в sentinel-ошибку сервиса; «ответ без данных» выражается статус-кодом, а не сообщением `Error`; добавляется сценарий недоступного auth.

## Impact

- Контракты: `api/grpc/v1/auth.proto` и его генераты `auth.pb.go`, `auth_grpc.pb.go`; `openspec/specs/report-delivery` (дельта).
- Toolkit: `toolkit/pkg/auth/client` (sentinel-ошибки пакета, таблица перевода в четырёх методах).
- auth: gRPC-порт `auth/internal/port/grpc/private`.
- reporting: адаптер `reporting/internal/adapter/auth_service` и его тест.
- Tooling: `taskfile.yml` (раздел `vars:`, задача `contracts:tools`).
- Документация: `docs/auth/docs.md`, `question/docs/DEVELOPMENT.md`, `question/docs/DEPLOYMENT.md`; новый ADR — `docs/adr/grpc-error-statuses.md`.
- Не меняются: HTTP-контракты и ошибки HTTP (часть 1), события NATS (часть 3), CI и `AGENTS.md` (часть 4); `entities`, `cases` и `pkg/application` всех сервисов; адаптер question; правила импортов; `go.mod` (новых зависимостей нет).
- Фронтенд (отдельный репозиторий): не затронут — меняется только обмен сервисов между собой по gRPC.
