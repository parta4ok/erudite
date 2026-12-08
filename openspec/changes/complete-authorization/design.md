# Design: complete-authorization

## Context

Права — строки в `rights TEXT[]`, словарь в `toolkit/pkg/accessor/rights.go`. Таблица `auth.users` без UNIQUE на `uid`/`name`; `StoreUser` проверяет существование в транзакции перед вставкой. Команды возвращают `CommandResult{Success, Message, Payload any}`. Секреты — в `deployment/auth.yaml`.

## Goals / Non-Goals

- Goal: недопустимые данные отвергаются на границе (4xx), а не падают в БД (500); целостность — на уровне ограничений БД.
- Goal: отказ от слабо типизированного результата команд там, где команды и так переписываются под валидацию.
- Non-goal: dynamic registration (решение владельца — оставить), роли как отдельная сущность, RBAC/ABAC, refresh-токены.

## Decisions

### D1: Валидация прав — в командах, словарь — в toolkit

Словарь имён остаётся в `toolkit/pkg/accessor` (его импортируют question и reporting для прав на маршрутах). Проверка `accessor.IsKnownRight` выполняется в командах auth; для этого правило импортов `cases` расширяется исключением `toolkit/pkg/accessor` (кросс-сервисный словарь, как `tracer`) — фиксируется в AGENTS.md и depguard. `entities` остаётся без импорта toolkit. Команда возвращает `ErrInvalidParam`.

### D2: Уникальность — ограничением БД

Миграция `CREATE UNIQUE INDEX ... ON auth.users (uid)` и `(name)` (перед этим — проверка absence дублей: при наличии миграция падает с понятной ошибкой). `StoreUser`: удалён `SELECT ... FOR check`, вставка полагается на ограничение; `pgconn.PgError` код `23505` → `ErrAlreadyExists`. `UpdateUser`: то же для `name`.

### D3: Последний администратор

Команды `DeleteUser` и `UpdateUser` перед изменением проверяют: если цель имеет право `admin` и `CountUsersWithRight("admin") == 1` (и изменение лишает её `admin`) → `ErrLastAdmin` (→ 409). Проверка и изменение в одной транзакции с `SELECT ... FOR UPDATE` на цели, чтобы две параллельные операции не обошли guard.

### D4: Ссылочная целостность

`AddGroup`: `GetUserByID(linked_id)` + проверка `mentor` в правах → иначе `ErrInvalidParam` (422). `AddUser`/`UpdateUser`: `GroupID != ""` → `GroupExists` → иначе `ErrNotFound` (404). Нарушение FK в БД мапится в `ErrNotFound` как fallback.

### D5: Пароль — 8 символов (подтверждено владельцем 2026-12-08)

Минимум 8, без требований по complexity (решение владельца). Порог — константа в `entities` (`MinPasswordLength = 8`), без конфигурации: смена политики — изменение доменного правила, а не параметра развёртывания.

### D6: Типизированные результаты команд

`Command` → `Exec(ctx) (T, error)` через параметризованный интерфейс `Command[T]`; `CommandFactory` возвращает конкретные команды (`*SignInCommand` с `Exec(ctx) (*Session, error)` и т.п.). Обработчики и gRPC перестают делать type assertion. `Success bool` исчезает: ошибка — единственный сигнал отказа. Моки регенерируются.

### D7: Секреты

`config`: `jwt.secret` и `postgres.connection` читаются через `viper.AutomaticEnv` с `SetEnvPrefix("AUTH")` (`AUTH_JWT_SECRET`, `AUTH_POSTGRES_CONNECTION`); при пустом значении — ошибка старта. `deployment/auth.yaml` — без значений; `.env.example` документирует имена; compose передаёт через `env_file`. Полная схема конфигурации — `unify-config-observability`.

## Risks / Trade-offs

- **Миграция UNIQUE на живых данных** — при существующих дублях требует ручной очистки; миграция намеренно падает, а не «выбирает победителя».
- **D6 — большой дифф по auth** — ограничен одним change, идёт после `unify-contracts` (обработчики уже переписаны под envelope).
- **Guard последнего администратора при параллельных операциях** — закрывается `FOR UPDATE` на строке цели; два разных администратора могут одновременно снять `admin` друг с друга — редкий сценарий, фиксируется как известное ограничение.
