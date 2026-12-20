# Tasks: fix-critical-pipeline-bugs

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

## 1. auth: хранилище

- [ ] 1.1 `GetLinkedUsers`: колонки ментора сканируются в допускающие NULL значения; ментор отсутствует → `LinkedUsers{Student, Recipient: nil}`, ошибка не возвращается
- [ ] 1.2 `GetMentorGroups`: ментор без групп → пустой `[]*entities.Group`, `nil`-ошибка; ветка `ErrNotFound` для пустого результата удалена
- [ ] 1.3 L1-тесты: студент без группы → `Recipient == nil`, `Student` заполнен; ментор без групп → пустой срез

## 2. auth: HTTP mentor-groups

- [ ] 2.1 `GetMentorGroups`: `user_id` из пути сравнивается с `accessor.Subject(ctx)`; несовпадение → `ErrForbidden` (403)
- [ ] 2.2 L2-сценарий: ментор B запрашивает группы ментора A → 403; ментор без групп → 200 `[]`

## 3. reporting

- [ ] 3.1 Адаптер auth: `GetUserByID` и `GetGroupTitleByID` проверяют `User == nil` / `Group == nil` и `Error` → `ErrNotFound`; `GetLinkedUsers` при `Recipient == nil` → `ErrNotFound`; nil-deref исключён
- [ ] 3.2 `DeliverySessionResult`: при `ErrNotFound` от auth — warn в лог, `return nil` (ack), без Nak
- [ ] 3.3 `Worker`: `defer recover()` → лог ошибки, воркер продолжает работу; unit-тест на паническую задачу
- [ ] 3.4 Unit-тесты адаптера: ответ с пустым `User` и `Error` → `ErrNotFound` (gRPC-мок через bufconn или мок клиента)

## 4. Tooling

- [ ] 4.1 `.github/actions/setup-environment`: `.env` содержит обе переменные (`MAIL_PASSWORD`, `TG_BOT_TOKEN`) — вторая строка дописывается, а не перезаписывает файл
- [ ] 4.2 `toolkit/nats/migrations/cmd/main.go`: при ошибке миграции — `os.Exit(1)`; при неизвестном mode — тоже

## 5. Проверка

- [ ] 5.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [ ] 5.2 `task l1_test` — зелёный
- [ ] 5.3 L2: сессия студента без группы завершается 200; в логах reporting — предупреждение без Nak; reporting жив; `GET /{mentor}/mentor-groups` чужим ментором → 403
- [ ] 5.4 `docker compose up nats-migrations` при недоступном NATS завершается неуспешно
