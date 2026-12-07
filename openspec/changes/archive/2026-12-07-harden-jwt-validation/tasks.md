# Tasks: harden-jwt-validation

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено. На момент утверждения change всё не начато.

## 1. JWT-провайдер

- [x] 1.1 В `Introspect`: `jwt.ParseWithClaims` с `WithIssuer(p.iss)` и `WithExpirationRequired()`; после парсинга — проверка пересечения `claims.Audience` с `p.aud` (несовпадение → ErrInvalidJWT)
- [x] 1.2 Убрать `Rights` из `UserClaimsDTO` и из эмиссии в `Generate`; `Introspect` возвращает клеймы без прав (Rights заполняет команда интроспекции из БД)

## 2. Тесты провайдера

- [x] 2.1 Обновить `provider_test.go`: убрать ассертацию прав из токен-клеймов; раскомментировать/актуализировать `Introspect_Success`; добавить кейсы «токен с чужим iss», «токен с чужим aud», «токен без exp» → ErrInvalidJWT (токены генерируются вручную через jwt.NewWithClaims)

## 3. Конфигурация

- [x] 3.1 `deployment/auth.yaml`: `jwt.ttl` 24h → 2h

## 4. Переименование

- [x] 4.1 `NewIntrospectedCommand` → `NewIntrospectCommand` в интерфейсе `port.CommandFactory`, реализации в `cases`, gRPC-хендлере, адаптере `introspector`; перегенерировать мок порта (`go generate ./auth/internal/port/...`)

## 5. Проверка

- [x] 5.1 `go build ./... && go test ./... && golangci-lint run` — зелёные
- [x] 5.2 `task l2_test` — зелёный (токены генерируются и валидируются одной конфигурацией)
- [x] 5.3 `grep -rn "NewIntrospectedCommand" --include="*.go"` — пусто; `grep -rn "authoriztion"` — пусто
