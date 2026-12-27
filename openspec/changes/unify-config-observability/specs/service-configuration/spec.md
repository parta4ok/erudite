## ADDED Requirements

### Requirement: Строгая валидация при старте

Каждый сервис SHALL загружать конфигурацию через единый загрузчик toolkit и завершать запуск с ошибкой, перечисляющей отсутствующие или невалидные ключи (например `question.http.public.addr: required`, `question.session.time_to_respond: invalid duration`). Молчаливые значения по умолчанию для обязательных ключей SHALL отсутствовать; значения по умолчанию допустимы только для ключей, объявленных опциональными в схеме.

#### Scenario: Отсутствует адрес

- **WHEN** question запускается без ключа `question.http.public.addr`
- **THEN** процесс завершается до открытия портов с сообщением, содержащим имя ключа

#### Scenario: Невалидная длительность

- **WHEN** ключ `question.session.time_to_respond` содержит `abc`
- **THEN** процесс завершается с ошибкой валидации, а не подставляет значение по умолчанию

### Requirement: Единая схема и переопределение окружением

Ключи SHALL следовать схеме `<service>.http.public.addr`, `<service>.storage.postgres.dsn`, `<service>.nats.url`, `<service>.tracing.enabled|endpoint`, `<service>.shutdown_timeout`; адрес — полный `host:port`. Любой ключ SHALL переопределяться переменной окружения `<SERVICE>_<KEY>` (`QUESTION_SESSION_TIME_TO_RESPOND`). Мёртвые ключи SHALL отсутствовать в `deployment/*.yaml`.

#### Scenario: Переопределение окружением

- **WHEN** задано `QUESTION_SESSION_DAY_SESSION_LIMIT=3`
- **THEN** сервис использует лимит 3 независимо от значения в yaml

#### Scenario: Адрес в одном формате

- **WHEN** выполняется grep по `deployment/*.yaml` на `port:`
- **THEN** все адреса — полного вида `:8080`; конкатенация `":" + port` в wiring отсутствует

### Requirement: Проверка схемы в CI

CI SHALL проверять `deployment/*.yaml` на соответствие схеме каждого сервиса (загрузка конфигурации в тестовом режиме без запуска портов); неизвестные ключи — ошибка.

#### Scenario: Опечатка в ключе

- **WHEN** в `deployment/question.yaml` добавлен ключ `question.session.day_session_limt`
- **THEN** проверка схемы падает с именем неизвестного ключа

### Requirement: Секреты из окружения

JWT-секрет и DSN хранилища auth SHALL читаться из окружения по общей схеме (`AUTH_JWT_SECRET`, `AUTH_STORAGE_POSTGRES_DSN`); отсутствие или пустое значение → сервис не стартует с понятной ошибкой. В `deployment/auth.yaml` для них SHALL оставаться только заглушки; реальные значения в репозитории SHALL отсутствовать.

#### Scenario: Старт без секрета

- **WHEN** auth запускается без `AUTH_JWT_SECRET`
- **THEN** процесс завершается с ошибкой конфигурации до открытия портов

#### Scenario: Проверка репозитория

- **WHEN** выполняется `git grep -l erudite_secret -- . ':!openspec'`
- **THEN** результат пуст
