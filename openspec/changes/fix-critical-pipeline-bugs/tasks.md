# Tasks: fix-critical-pipeline-bugs

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

Группы идут по кругу «тесты → реализация» строго по порядку: 1 → 2 → 3 → 4 → 5. Ссылки `D…` — решения `design.md`. Тесты каждой группы пишет тестировщик по швам из раздела «Швы для тестов». Правки tooling (2.5, 4.1, 4.2) идут отдельными коммитами и не смешиваются с бизнес-изменениями.

## 1. auth: студент без ментора

- [ ] 1.1 `auth/internal/entities/linked_users.go`: комментарий к полю `Recipient` — `nil` означает, что у студента нет ментора (D1); код сущности не меняется. Проверка: текст соответствует 1.2 и таблице D4
- [ ] 1.2 `auth/internal/adapter/storage/postgres/storage.go`, `GetLinkedUsers`: NULL в колонках ментора даёт `Recipient == nil` и заполненного студента без ошибки; отсутствие строки студента даёт `ErrNotFound` (D1). Проверка: L1-тесты (`KVS_TEST_L1`) — студент без `GroupID`, студент в группе с `linked_id` несуществующего пользователя; `TestStorage_FlowWithGroupAndLinkedUsers` остаётся зелёным; `task l1_test`
- [ ] 1.3 `auth/internal/port/grpc/private/server.go`, `GetLinkedUsers`: получатель отсутствует — ответ несёт пустой `Recipient`, заполненного студента и пустое сообщение `Error` (D1). Проверка: изолированный тест с моками `port/testdata` и `entities/testdata`
- [ ] 1.4 `docs/auth/docs.md`: в разделе gRPC API описан `GetLinkedUsers` — получатель отсутствует у студента без ментора (D1). Проверка: текст соответствует 1.2 и 1.3

## 2. auth: mentor-groups

- [ ] 2.1 `auth/internal/adapter/storage/postgres/storage.go`, `GetMentorGroups`: ментор без групп получает непустой срез длины 0 без ошибки; запрос студентов не выполняется (D3). Проверка: L1-тест; `task l1_test`
- [ ] 2.2 `auth/internal/port/http/public/server.go`, `GetMentorGroups`: субъект токена не совпадает с `user_id` — 403 до вызова команды; совпадает — 200 с массивом (D2). Проверка: изолированные тесты (`httptest`, мок `port/testdata`, claims в контексте запроса) — чужой идентификатор, отсутствие claims, свой идентификатор
- [ ] 2.3 `auth/internal/port/grpc/private/server.go`, `GetMentorGroups`: ментор без групп получает пустой `Groups` и пустой `Error` (D3). Проверка: изолированный тест с моками `port/testdata` и `entities/testdata` — обработчик не меняется, тест сразу зелёный и подтверждает неизменность gRPC-ответа
- [ ] 2.4 `test/l2/auth_l2_test.go`: ментор B запрашивает группы ментора A — 403; ментор без групп — 200 и `[]` (D2, D3). Проверка: `go vet -tags=KVS_TEST_L2 ./...`; прогон — в CI
- [ ] 2.5 `taskfile.yml`, `swag_gen_auth`: добавить `--exclude internal/adapter` (D10). Проверка (swag v1.16.4): на неизменённых аннотациях `task swag_gen_auth` оставляет пустым `git diff -- api/http/v1/auth/swagger.json`. Отдельный коммит tooling
- [ ] 2.6 `auth/internal/port/http/public/server.go`: убрать `@Failure 404` из аннотации `GetMentorGroups`; выполнить `task swag_gen_auth`, результат — `api/http/v1/auth/swagger.json` (D10). Проверка: дифф `swagger.json` содержит только ответ 404 у `/auth/v1/{user_id}/mentor-groups`
- [ ] 2.7 `docs/auth/docs.md`: в разделе HTTP API описан `GET /auth/v1/{user_id}/mentor-groups` — право `mentor`, только свои группы, пустой массив вместо 404 (D2, D3). Проверка: текст соответствует 2.1–2.3

## 3. reporting

- [ ] 3.1 `reporting/internal/adapter/auth_service/auth.go`: `NewAuthService(port string, opts ...Option)` и `WithDialOptions(...grpc.DialOption)`; `reporting/pkg/application` не меняется (D7). Проверка: `go build ./...`; вызов без опций работает как раньше (`go test ./reporting/...`)
- [ ] 3.2 `reporting/internal/adapter/auth_service/auth.go`: nil-guard и единое правило ошибок D4 для `GetLinkedUsers`, `GetUserByID`, `GetGroupTitleByID`; доступ к полям ответа — через `Get…()`. Проверка: изолированные тесты (`grpc/test/bufconn`, fake `authv1.AuthServiceServer`) только на достижимые ответы (таблица D4) — успех; ответ с непустым `Error` даёт `ErrInternal` с текстом в обёртке; для `GetLinkedUsers` дополнительно пустой `Recipient` даёт `ErrNotFound`, записей Error нет (лог через подмену обработчика, как в 3.3). `GetMentorGroups` не меняется — без теста
- [ ] 3.3 `reporting/internal/cases/reporting_service.go`: терминальный исход после `GetLinkedUsers` в `DeliverySessionResult` (D5). Проверка: unit-тесты — (1) `GetLinkedUsers` вернул `ErrNotFound`: `ReportEvent` не вызван, запись Warn с `user_id`, записей Error нет, следующая задача выполнена; (2) охрана условия: `GetLinkedUsers` вернул `ErrInternal` — задача возвращает ошибку, запись Error есть, `ReportEvent` не вызван, следующая задача выполнена. Кейс (2) зелёный до правки — тот же статус, что у 2.3; он охраняет ветку «не `ErrNotFound`»
- [ ] 3.4 `reporting/internal/cases/reporting_service.go`: `runTask` с recover, `Worker` выполняет задачи через него (D6). Проверка: unit-тест — паникующая задача, за ней корректная: тест-процесс жив, запись Error содержит значение паники, `ReportEvent` вызван для второй задачи

L2-теста для отчёта сессии нет — обоснование в `design.md`, раздел «Швы для тестов».

## 4. Tooling

Юнит-тестов нет: `os.Exit` и запись файла в CI проверяются командами. Тестировщику в этой группе писать нечего.

- [ ] 4.1 `.github/actions/setup-environment/action.yml`: `.env` содержит обе переменные — вторая строка дописывает файл (D8). Проверка: в диффе `>>`; job L2 в CI зелёный
- [ ] 4.2 `toolkit/nats/migrations/cmd/main.go`: ветки `up`, `down` и неизвестного режима завершаются с кодом 1 (D9). Проверка: `docker compose --profile l1 run --rm -e MIGRATION_MODE=bogus nats-migrations; echo $?` — до правки 0, после 1

## 5. Интеграционные проверки

- [ ] 5.1 `go build ./... && go vet ./... && golangci-lint run -c ./.golangci.yml ./... && go test ./... && go test -race -tags=KVS_TEST_CONCURRENT ./...` — зелёные; `grep -rn 'panic("not implemented")' --include="*.go" --exclude="*_test.go" .` — пусто
- [ ] 5.2 `go vet -tags=KVS_TEST_L2 ./...`, `task l1_test`, `task swag_gen_auth && git status --porcelain api/` (вывод пуст) — зелёные
- [ ] 5.3 CI на PR зелёный (L1, L2)
