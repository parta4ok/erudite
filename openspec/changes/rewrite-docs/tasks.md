# Tasks: rewrite-docs

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато. Последний change программы: описывает реализованное, ничего не обещает.

## 1. Удаление устаревшего

- [ ] 1.1 Удалить `question/docs/{API,ARCHITECTURE,DEPLOYMENT,DEVELOPMENT,DIAGRAMS,README}.md`, `docs/auth/docs.md`, `docs/question/docs.md`, `notificationhub/docs/*`, `reporting/docs/case.md`; ссылки из README и taskfile обновлены
- [ ] 1.2 `CLAUDE.md`: заглушки `_Add …_` удалены; файл — указатель на AGENTS.md, readme и `docs/architecture.md`

## 2. Новая документация

- [ ] 2.1 `docs/architecture.md`: сервисы и ответственности, слои и правила импортов (соответствуют depguard), синхронные контракты (HTTP — `api/http`, gRPC — `api/grpc`), асинхронные (`toolkit/pkg/events/v1`, субъекты, at-least-once, ack/nak-политика), потоки (регистрация/вход, сессия, отчёт, уведомление), конфигурация (схема, env), наблюдаемость (health, request-id, tracing), таблица «capability → сервис → спека»
- [ ] 2.2 `docs/adr/`: по одной заметке на решение из design.md изменений программы (limit-семантика, upsert сессий, outbox at-least-once, статус-коды gRPC, 202 для отчётов, sink-режим, backoff без DLQ, строгая конфигурация) — контекст/решение/последствия, кратко
- [ ] 2.3 `readme.md`: возможности, контракты, быстрый старт с `.env.example`, тесты (unit/L1/L2, coverage-гейт), структура репозитория; без устаревших обещаний

## 3. OpenSpec

- [ ] 3.1 `Purpose` заполнен во всех `openspec/specs/*/spec.md` (auth-http-access, question-http-access, reporting-http-access, report-delivery, service-health, auth-grpc-contract, event-contract, user-management, session-lifecycle, outbox, notification-delivery, service-configuration, service-observability, agent-workflow); `openspec validate --all` без предупреждений о placeholder
- [ ] 3.2 `openspec/specs/README.md`: карта capabilities и их владельцев

## 4. Правила

- [ ] 4.1 `AGENTS.md`: финальная сверка — правила импортов (исключение `toolkit/pkg/accessor` для cases), имена задач taskfile, testing-пороги, ссылки на `docs/architecture.md`; `bd remember` ключевых решений программы

## 5. Проверка

- [ ] 5.1 Все внутренние ссылки в `readme.md`, `docs/**`, `AGENTS.md` разрешаются (скрипт/`lychee` не требуется — ручная проверка списком)
- [ ] 5.2 `openspec validate --all --strict` зелёный без предупреждений
