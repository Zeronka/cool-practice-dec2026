# Backend: задачи Яна

Изменения относятся к issues #3 (схема БД), #8 (auth-middleware), #10
(интеграционные тесты пользователей). Основа контракта — `../docs/BASELINE.md`.
Скелет приложения (`main.go`, конфиг, роутер, единый обработчик ошибок) описан
ниже в разделе «Скелет приложения». JWT-модуль и CRUD пользователей находятся
в задачах Артура и здесь не подменляются.

```text
internal/
├── models/user.go        # данные пользователя для проверки сессии
├── schemas/auth.go       # поля JWT
├── exceptions/user.go    # ошибки пользователя и авторизации
├── repository/user.go    # запрос пользователя к PostgreSQL
├── service/auth.go       # проверка токена и состояния пользователя
└── middleware/auth.go    # Bearer-заголовок и HTTP-ответы
```

## Скелет приложения (#2)

Запуск из каталога `backend`:

```bash
go run .
```

Сервер слушает `:3000` — порт из vite-прокси фронтенда и `docker-compose.yml`.
Конфиг — переменные окружения: `PORT` (по умолчанию `3000`) и `JWT_SECRET`
(ключ подписи JWT, см. «JWT (#5)»). Go не читает `.env` сам: docker compose
передаёт переменные контейнеру, локально их выставляет оболочка
(`PORT=8080 go run .`).

```text
main.go                   # конфиг → приложение → Listen
internal/
├── config/config.go      # настройки из переменных окружения
├── handlers/errors.go    # единый формат ошибок
└── router/router.go      # приложение Fiber и группа /api/v1
```

Эндпоинты регистрируются на группе `/api/v1` в `internal/router`. Любая ошибка
возвращается как `{"error": "<текст>"}`: обработчику достаточно вернуть
`fiber.NewError(статус, "текст")` — код и текст попадут в ответ. Остальные
ошибки и паники отдают `500 {"error": "internal server error"}`, детали —
только в лог.

## PostgreSQL 18 и миграции (#3)

Из каталога `backend`:

```bash
export DATABASE_URL='postgres://messenger:password@localhost:5432/messenger?sslmode=disable'
go run ./cmd/migrate
```

CLI читает `DATABASE_URL` из окружения процесса. Если переменная записана в
`.env`, её передаёт контейнеру docker compose или загружает shell: приложение
и мигратор `.env` сами не читают.
Миграции не запускаются автоматически при старте текущего `main.go`.

`migrations/000001_initial.up.sql` создаёт `users`, `chats`, `chat_members`,
`messages`, уникальные ограничения на username/email, внешние ключи, проверки
лимитов и индексы для списка чатов, истории сообщений и каскадного удаления.
Пароль хранится в `users.password` как хеш; лимит 8–72 байта проверяется до
хеширования в приложении, к длине хеша он не применяется. `password_version`
начинается с 1. Временные поля имеют тип `TIMESTAMPTZ`.

Повторный запуск `up` безопасен. SQL и запись в `schema_migrations` применяются
в одной транзакции; advisory lock сериализует параллельные запуски мигратора.
Для отката начальной схемы (удаляет все данные мессенджера):

```bash
go run ./cmd/migrate -direction down
```

Правило «в private ровно два участника» остаётся проверкой приложения внутри
транзакции, без триггеров. При удалении пользователя или выходе из private
приложение должно удалить private-чаты с менее чем двумя участниками. Одних
FK для этого недостаточно: чат может принадлежать оставшемуся пользователю.
Удаление владельца каскадно удаляет его чаты; удаление чата — его сообщения и
участников; удаление пользователя — его сообщения и membership.

## JWT (#5)

`internal/token` выпускает и проверяет JWT (HS256). В токене `id`, `username`,
`privileges`, `password_version`, `iat` и `exp`; срок жизни — 6 часов
(`token.ExpiresIn == 21600`). `*token.Manager` реализует `service.TokenVerifier`.

Ключ подписи — переменная окружения `JWT_SECRET` (поле `JWTSecret` в конфиге):
случайная, не короче 32 байт, один и тот же на всех экземплярах бэкенда.
Значения по умолчанию нет — с пустым или коротким ключом `token.New` возвращает
ошибку.

```bash
export JWT_SECRET="$(openssl rand -hex 32)"
```

Подключение:

```go
tokens, err := token.New([]byte(cfg.JWTSecret))
if err != nil {
	return err
}
authService := service.NewAuthService(tokens, users)

// В login — после сверки пароля; данные пользователя взяты из БД:
signed, err := tokens.Issue(schemas.TokenClaims{
	ID:              user.ID,
	Username:        user.Username,
	Privileges:      user.Privileges,
	PasswordVersion: user.PasswordVersion,
})
// В ответе: {"token": signed, "expires_in": token.ExpiresIn, "user": ...}
```

`Verify` проверяет подпись, алгоритм и обязательный `exp`; сверку
`password_version` и прав с БД выполняет `service.AuthService`.

## Подключение авторизации (#8)

`internal/middleware.RequireAuth` — middleware Fiber **v3**. Проверка сессии
находится в `service.AuthService`, который получает две зависимости:

- `service.TokenVerifier`: реализует `*token.Manager` из `internal/token`
  (раздел «JWT (#5)»): `Verify(context.Context, string) (schemas.TokenClaims, error)`.
  До возврата claims он проверяет подпись, разрешённый алгоритм и обязательный
  `exp`. Невалидный или истёкший токен возвращает ошибку.
- `service.UserRepository`: готовый `repository.NewUserRepository(pool)`
  читает актуальную запись через `GetByID`.

Публичные обработчики регистрируются **до** middleware. Пример подключения
в роутере Артура (имена обработчиков здесь обозначают его код):

```go
users := repository.NewUserRepository(pool)
authService := service.NewAuthService(jwtVerifier, users)

api := app.Group("/api/v1")
api.Get("/health", health)
api.Post("/users", register)
api.Post("/auth/login", login)

api.Use(middleware.RequireAuth(authService))
api.Get("/users", listOrGetUser)
api.Patch("/users", updateUser)
api.Delete("/users", deleteUser)
```

В защищённом обработчике:

```go
user, ok := middleware.GetCurrentUser(c)
if !ok {
    return c.Status(401).JSON(fiber.Map{"error": "unauthorized"})
}
// user.ID, user.Username и user.Privileges взяты из БД.
```

Middleware возвращает `401 {"error":"unauthorized"}` при отсутствии или
неверном Bearer, ошибке JWT-проверки, отсутствии пользователя или несовпадении
`password_version`. При недоступной БД — `500` с общим JSON-сообщением без
деталей подключения. Запрос проверки ограничен пятью секундами. JWT-права
не используются вместо актуальных прав из БД.

Публичный `POST /users` нельзя закрывать обязательным middleware. Для
административного создания пользователя его обработчик отдельно проверяет
опциональный токен через `authService.GetCurrentUser(ctx, token)`; только
после успешной проверки и `user.Privileges == 1` учитывает `privileges` из тела.

## Проверки (#10)

Быстрые тесты middleware без БД:

```bash
go test ./...
```

Без переменных окружения интеграционные наборы явно выводят `SKIP` при `-v`.
Это не означает, что API уже реализован или прошёл проверку.

Для проверки схемы и middleware на PostgreSQL 18 можно поднять отдельную БД:

```bash
docker run --rm -d --name messenger-test-db \
  -e POSTGRES_USER=messenger_test -e POSTGRES_PASSWORD=messenger_test \
  -e POSTGRES_DB=messenger_test -p 127.0.0.1:55432:5432 postgres:18-alpine
export TEST_DATABASE_URL='postgres://messenger_test:messenger_test@localhost:55432/messenger_test?sslmode=disable'
go test -race -v ./... -timeout 2m
docker stop messenger-test-db
```

Дождитесь готовности БД (`docker exec messenger-test-db pg_isready -U
messenger_test`), прежде чем запускать тесты. Проверки БД создают отдельные
схемы и проверяют up/down/up, параллельный запуск миграций,
ограничения и каскады, смену `password_version` и удаление пользователя между
запросами middleware. В конце удаляются только эти тестовые схемы.

### Полный users API

После реализации задач Артура запустите backend на отдельной **тестовой** БД,
предварительно применив миграции. Затем:

```bash
export USER_API_BASE_URL='http://localhost:3000/api/v1'
export USER_API_DATABASE_URL='postgres://messenger_test:messenger_test@localhost:55432/messenger_test?sslmode=disable'
go test -v ./tests/integration -run '^TestUser' -timeout 2m
```

Обе переменные обязательны и должны указывать на один тестовый экземпляр.
Набор вызывает настоящие HTTP-эндпоинты. Тестовые пользователи имеют уникальный
префикс и удаляются после прогона; существующие записи не изменяются.
Для начального администратора тест регистрирует пользователя обычным API,
меняет его права SQL-запросом и авторизуется заново. Алгоритм хеширования
паролей тест не навязывает.

Покрытие JSON-сценариев из раздела «пользователи»:

| Эндпоинт | Проверки |
| --- | --- |
| POST /users | 201, обязательные поля/лимиты 400, конфликты 409, игнорирование privileges у гостя и обычного пользователя, создание админа админом, отсутствие пароля в ответе/открытого пароля в БД |
| POST /auth/login | 200 с token/expires_in/user, обязательные поля 400, неверные данные/отсутствующий пользователь 401, поля JWT и срок 6 часов |
| GET /users | 200 со своим пользователем, email только админу, отсутствие/невалидность авторизации 401 |
| GET /users?id=x | 200 с правилами видимости email, пустой id 400, отсутствующий пользователь 404 |
| PATCH /users?id=x | 200, отсутствие id 400, чужой профиль 403, отсутствие пользователя 404, конфликты 409, запрет самоповышения, изменение прав админом, обновление пароля и инвалидация сессий, сброс пароля админом |
| DELETE /users?id=x | 200 для себя/админа, отсутствие id 400, чужой профиль 403, отсутствие пользователя 404, каскады всех четырёх шагов, инвалидация токена удалённого пользователя |

В контракте одновременно описаны список `GET /users` без параметров и ошибка
«нет id» для одиночного профиля. Тест трактует это однозначно: отсутствие ключа
`id` — список, присутствующий пустой `?id=` — `400`.

До появления настоящих users-эндпоинтов полный HTTP-набор пройти не может;
его нельзя заменять заглушками и считать проверенным API.
