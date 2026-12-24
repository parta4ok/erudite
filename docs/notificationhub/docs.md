# Архитектура NotificationHub Service

## Введение
NotificationHub Service (далее - сервис уведомлений) является специализированным микросервисом в составе проекта Knowledge Validation System (далее - kvs, erudite), отвечающим за доставку уведомлений пользователям системы.

Сервис позволяет:
- Принимать события из NATS-брокера (стрим `report_stream`, субъект `report.>`) по контракту `toolkit/pkg/events/v1`;
- Достраивать из события сущность `entities.Event`: тип, формат, полезную нагрузку (байты) и получателя (`entities.User` с контактами);
- Отправлять уведомления через различные каналы связи (Telegram, Email);
- Обеспечивать надежную доставку сообщений с использованием паттерна Chain of Responsibility.

Сервис не обращается к другим сервисам: получатель и содержимое приходят в самом событии. События `report.session_result` и `report.passed_topics` (готовность отчёта) публикует reporting, событие `report.short_password` (динамическая регистрация) — auth.

## System Design
Сервис построен на основе событийно-ориентированной архитектуры и использует асинхронную обработку сообщений.
Сервис написан на языке Go.
Точкой входа является NATS-порт `toolkit/pkg/port/nats.Port`: он держит соединение и подписку (стрим `report_stream`, durable `report-consumer`), а обработчиком сообщений служит `notificationhub/internal/port/nats.Consumer`.
Потребитель разбирает конверт события, по типу события строит `entities.Event` и передаёт его в `MessageService`.
Для отправки уведомлений реализована цепочка нотификаторов с использованием паттерна Chain of Responsibility.

### Структура сервиса
```mermaid
graph TD
    subgraph Publishers[Сервисы-издатели]
        A[reporting - ReportReady]
        A2[auth - DynamicRegistrationStarted]
    end

    subgraph NATSBroker[NATS Broker]
        B[(Stream report_stream)]
    end

    subgraph NotificationHub[NotificationHub Service]
        C[NATS Port + Consumer]
        D[Message Service]
        F[Notifier Chain]
        G[Telegram Notifier]
        H[Mail Notifier]
    end

    subgraph External[External Services]
        J[Telegram Bot API]
        K[SMTP Server]
    end

    A --> |publish| B
    A2 --> |publish| B
    B --> |consume| C
    C --> D
    D --> F
    F --> G
    F --> H
    G --> |send document| J
    H --> |send email| K
```

## Структура проекта

### Диаграмма классов
```mermaid
classDiagram
    %% Core Entities
    class Event {
        <<interface>>
        +Kind() MessageType
        +Format() Format
        +Payload() []byte
        +GetRecipient() *User
        +FileName() string
    }

    class NormalEvent {
        -kind MessageType
        -format Format
        -payload []byte
        -recipient *User
        +NewNormalEvent(kind, format, payload, recipient) NormalEvent
    }

    class User {
        +ID string
        +Contacts map[DeliveryService]Contact
        +NewUser(id, contact) User
    }

    %% Chain of Responsibility Pattern
    class Notifier {
        <<interface>>
        +Notify(ctx, message) error
        +Next() Notifier
        +SetNextNotifier(notifier)
    }

    class TelegramNotifier {
        -bot BotAPI
        -next Notifier
        +NewTelegramNotifier(next, token) TelegramNotifier
        +Notify(ctx, message) error
        +Next() Notifier
        +SetNextNotifier(notifier)
        -checkTelegramInContacts(contacts) Contact
    }

    class MailNotifier {
        -next Notifier
        -host string
        -baseMail string
        -basePort string
        -pwd string
        +NewMailNotifier(next, host, baseMail, basePort, pwd) MailNotifier
        +Notify(ctx, message) error
        +Next() Notifier
        +SetNextNotifier(notifier)
        -checkMailInContacts(contacts) Contact
        -createEmailWithAttachment(message, email) []byte
    }

    %% Use Cases
    class MessageService {
        -notifier Notifier
        +NewMessageService(notifier) MessageService
        +SendMessage(ctx, message) error
    }

    %% Ports
    class MessageServicePort {
        <<interface>>
        +SendMessage(ctx, message) error
    }

    class Consumer {
        -service MessageServicePort
        +NewConsumer(service) Consumer
        +HandleMessage(msg)
        -processEvent(msg) error
        -skipMessage(msg, err)
    }

    %% Relations - Chain of Responsibility
    TelegramNotifier ..|> Notifier : implements
    MailNotifier ..|> Notifier : implements
    TelegramNotifier --> Notifier : next
    MailNotifier --> Notifier : next

    %% Relations - Use Cases
    MessageService --> Notifier : uses
    MessageService ..|> MessageServicePort : implements

    %% Relations - Ports
    Consumer --> MessageServicePort : uses
    Consumer --> Event : builds

    %% Relations - Entities
    NormalEvent ..|> Event : implements
    Event --> User : recipient
```

### Диаграммы последовательностей

#### 1. Основной процесс обработки уведомления

```mermaid
sequenceDiagram
    participant ReportingService
    participant NATS
    participant NATSPort
    participant Consumer
    participant MessageService
    participant NotifierChain
    participant TelegramNotifier
    participant MailNotifier
    participant TelegramAPI
    participant SMTPServer

    ReportingService->>NATS: Publish ReportReady
    NATS->>NATSPort: Consume message
    NATSPort->>Consumer: HandleMessage(msg)
    Consumer->>Consumer: Unmarshal envelope (events/v1)
    Consumer->>Consumer: Build Event (kind, format, payload, recipient)
    Consumer->>MessageService: SendMessage(ctx, event)

    MessageService->>NotifierChain: Notify(ctx, event)
    NotifierChain->>TelegramNotifier: Notify(ctx, event)

    alt Telegram contact found
        TelegramNotifier->>TelegramAPI: Send document
        TelegramAPI-->>TelegramNotifier: Success
    else Telegram contact not found
        TelegramNotifier->>MailNotifier: Notify(ctx, event)
        alt Email contact found
            MailNotifier->>SMTPServer: Send email
            SMTPServer-->>MailNotifier: Success
        else Email contact not found
            MailNotifier-->>TelegramNotifier: No contacts available
        end
    end

    NotifierChain-->>MessageService: Notification result
    MessageService-->>Consumer: Processing complete
    Consumer->>NATS: Ack
```

Нечитаемое событие (неизвестный тип, версия, отсутствие получателя) потребитель подтверждает без повторной доставки (`skipMessage`); сбой доставки уведомления приводит к повторной доставке сообщения (Nak).

#### 2. Паттерн Chain of Responsibility в действии

```mermaid
sequenceDiagram
    participant MessageService
    participant TelegramNotifier
    participant MailNotifier

    Note over MessageService,MailNotifier: Chain: Telegram -> Mail -> nil

    MessageService->>TelegramNotifier: Notify(ctx, event)
    TelegramNotifier->>TelegramNotifier: checkTelegramInContacts()

    alt Telegram contact exists and valid
        TelegramNotifier->>TelegramNotifier: send document
        alt Message sent successfully
            TelegramNotifier-->>MessageService: Success
        else Send failed
            TelegramNotifier->>TelegramNotifier: Next()
            TelegramNotifier->>MailNotifier: Notify(ctx, event)
            Note over MailNotifier: Fallback to next notifier
        end
    else No Telegram contact
        TelegramNotifier->>TelegramNotifier: Next()
        TelegramNotifier->>MailNotifier: Notify(ctx, event)

        MailNotifier->>MailNotifier: checkMailInContacts()
        alt Email contact exists and valid
            MailNotifier->>MailNotifier: sendEmail()
            alt Email sent successfully
                MailNotifier-->>TelegramNotifier: Success
            else Send failed
                MailNotifier->>MailNotifier: Next()
                Note over MailNotifier: Mail notifier is last. Message not be sent
            end
        else No Email contact
            MailNotifier->>MailNotifier: Next()
            Note over MailNotifier: Mail notifier is last. Message not be sent
        end
    end
```

#### 3. Инициализация цепочки нотификаторов

```mermaid
sequenceDiagram
    participant Main
    participant TelegramNotifier
    participant MailNotifier
    participant MessageService

    Main->>MailNotifier: NewMailNotifier(nil, smtp, mail, port, pwd)
    MailNotifier-->>Main: mailNotifier

    Main->>TelegramNotifier: NewTelegramNotifier(mailNotifier, token)
    TelegramNotifier-->>Main: telegramNotifier

    Main->>MessageService: NewMessageService(telegramNotifier)
    MessageService-->>Main: messageService

    Note over Main: Chain configured: Telegram -> Mail -> nil
```

## Паттерны проектирования

### Chain of Responsibility (Цепочка обязанностей)

Сервис уведомлений активно использует паттерн Chain of Responsibility для обеспечения надежной доставки сообщений через различные каналы связи.

#### Структура паттерна:

1. **Интерфейс Handler (Notifier)**:
   ```go
   type Notifier interface {
       Notify(ctx context.Context, message entities.Event) error
       Next() Notifier
       SetNextNotifier(notifier Notifier)
   }
   ```

2. **Конкретные обработчики**:
   - `TelegramNotifier` - отправка через Telegram Bot API
   - `MailNotifier` - отправка через SMTP

#### Преимущества использования:

1. **Гибкость**: Легко добавлять новые способы уведомлений
2. **Надежность**: Если один канал недоступен, используется следующий
3. **Разделение ответственности**: Каждый нотификатор отвечает только за свой канал
4. **Конфигурируемость**: Порядок обработчиков настраивается при инициализации

#### Алгоритм работы:

1. MessageService получает событие
2. Вызывает первый нотификатор в цепочке (TelegramNotifier)
3. Нотификатор проверяет наличие контактов для своего канала
4. Если контакты найдены - пытается отправить сообщение
5. При успехе - возвращает успех
6. При неудаче или отсутствии контактов - передает управление следующему нотификатору
7. Процесс повторяется до успешной отправки или исчерпания цепочки

### Другие паттерны:

1. **Dependency Injection**: Внедрение зависимостей через конструкторы
2. **Event-Driven Architecture**: Асинхронная обработка событий через NATS

## Ключевые компоненты

### Entities (Сущности)
- **Event / NormalEvent**: Событие к доставке — тип, формат, полезная нагрузка, получатель
- **User**: Получатель уведомления с картой контактов (`telegram`, `email`)
- **MessageType / Format**: Контрактные типы событий (`session_result`, `passed_topics`, `report.short_password`) и формат полезной нагрузки

### Use Cases (Случаи использования)
- **MessageService**: Основной сервис обработки сообщений
- **Notifier Chain**: Цепочка нотификаторов для отправки уведомлений

### Adapters (Адаптеры)
- **TelegramNotifier**: Адаптер для отправки через Telegram
- **MailNotifier**: Адаптер для отправки через Email
- **config**: Чтение настроек сервиса

### Ports (Порты)
- **NATS Port** (`toolkit/pkg/port/nats.Port` + `internal/port/nats.Consumer`): Потребитель сообщений из брокера
- **MessageService**: Интерфейс сервиса сообщений (`internal/port`)
- **Health Port** (`toolkit/pkg/port/health`): Проверки живости и готовности; готовность проверяет NATS-порт

## Безопасность и Надежность

1. **Graceful Degradation**: При недоступности одного канала используется другой
2. **Error Handling**: Обработка ошибок на каждом уровне цепочки
3. **Logging**: Подробное логирование процесса доставки; адрес получателя не попадает в журнал
4. **Authentication**: Использование токенов для внешних API (`TG_BOT_TOKEN`, `EMAIL_PASSWORD`)
5. **Validation**: Проверка входных данных на всех этапах

## Конфигурация

Сервис настраивается через YAML-конфигурацию и переменные окружения:
- NATS connection settings (`nats.url`, `nats.subject`)
- Telegram Bot Token (переменная окружения `TG_BOT_TOKEN`)
- SMTP server settings (`notificationhub.notifiers.email.*`; пароль — переменная окружения `EMAIL_PASSWORD`)
- Health port (`notificationhub.health.port`, `notificationhub.health.timeout`)

## Мониторинг

Сервис предоставляет логирование для отслеживания:
- Получения сообщений из NATS
- Успешности отправки уведомлений
- Переключений между нотификаторами
- Ошибок в цепочке обработки

Такая архитектура обеспечивает высокую надежность доставки уведомлений и простоту расширения функциональности сервиса.
