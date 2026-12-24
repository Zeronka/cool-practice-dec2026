# Backend

API мессенджера на Go и Fiber v3. База данных — PostgreSQL 18, драйвер — pgx.
Контракт запросов и ответов: [BASELINE.md](../docs/BASELINE.md).

## Запуск

Из каталога `backend`:

```bash
export DATABASE_URL='postgres://messenger:password@localhost:5432/messenger?sslmode=disable'
export JWT_SECRET="$(openssl rand -hex 32)"
go run ./cmd/migrate
go run .
```

Сервер слушает порт из `PORT`, по умолчанию `3000`. Переменные окружения
передаются через shell или Docker Compose; приложение само не читает `.env`.
`JWT_SECRET` должен содержать не менее 32 байт и оставаться одинаковым на всех
экземплярах сервера. Миграции запускаются отдельной командой до старта API.

## Маршруты

Базовый путь — `/api/v1`.

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET | `/health` | Проверка живости без авторизации |
| POST | `/users` | Регистрация или создание пользователя администратором |
| POST | `/auth/login` | Вход по username и password |
| GET | `/users` | Список пользователей |
| GET | `/users?id=…` | Профиль пользователя |
| PATCH | `/users?id=…` | Изменение профиля и пароля |
| DELETE | `/users?id=…` | Удаление пользователя |
| GET | `/messages?chat_id=…` | История сообщений |
| POST | `/messages` | Отправка сообщения |
| PATCH | `/messages?id=…` | Изменение сообщения |
| DELETE | `/messages?id=…` | Удаление сообщения |

Проверка живости также доступна по корневому пути `/health` для Docker.
Ошибки возвращаются в формате `{"error":"текст ошибки"}`.

Защищённые маршруты принимают `Authorization: Bearer <token>`. JWT действует
6 часов. При каждом запросе проверяются наличие пользователя и совпадение
`password_version` с БД. Смена пароля увеличивает версию и отменяет старые
сессии. При смене своего пароля ответ содержит новый токен.

Email в общем списке видит только администратор. В профиле email доступен
самому пользователю и администратору. Поле `privileges` в запросах учитывается
только для администратора; при обычной регистрации пользователь получает права 0.

История сообщений доступна участникам чата. По умолчанию возвращаются последние
150 сообщений в порядке от старых к новым. Параметр `limit` задаёт размер страницы,
`before` — ID, до которого нужно загрузить историю. Отправитель берётся из токена.
Редактировать и удалять сообщения могут автор или администратор, состоящие в чате.
При изменении текста обновляется `edited_at`.

## Структура

```text
internal/
├── config/        # настройки приложения
├── handlers/      # HTTP-запросы и ответы
├── middleware/    # авторизация
├── models/        # данные приложения
├── schemas/       # тела запросов и ответов
├── repository/    # запросы к PostgreSQL
├── service/       # проверки и операции приложения
├── password/      # bcrypt
├── token/         # JWT
└── validation/    # ограничения полей
```

## Миграции

`go run ./cmd/migrate` применяет начальную схему один раз. Изменения и запись
в `schema_migrations` сохраняются в общей транзакции. Блокировка сериализует
параллельные запуски мигратора.

Откат удаляет таблицы мессенджера вместе с данными:

```bash
go run ./cmd/migrate -direction down
```

Удаление пользователя выполняется в транзакции: удаляются его сообщения,
участие в чатах, private-чаты с менее чем двумя участниками и чаты, которыми
он владел. `repository.CleanupPrivateChats` используется внутри транзакции
после удаления membership.

## Тесты

Быстрые проверки без БД:

```bash
go test ./...
go vet ./...
```

Для всех интеграционных проверок нужна отдельная PostgreSQL 18:

```bash
docker run --rm -d --name messenger-test-db \
  -e POSTGRES_USER=messenger_test -e POSTGRES_PASSWORD=messenger_test \
  -e POSTGRES_DB=messenger_test -p 127.0.0.1:55432:5432 postgres:18-alpine
export TEST_DATABASE_URL='postgres://messenger_test:messenger_test@localhost:55432/messenger_test?sslmode=disable'
go test -race -v ./... -timeout 2m
docker stop messenger-test-db
```

Перед тестами дождитесь готовности БД командой
`docker exec messenger-test-db pg_isready -U messenger_test`.
Каждый тест создаёт собственную схему и удаляет её после завершения. API
проверяется через настоящий роутер, JWT, обработчики и запросы к PostgreSQL.
Без `TEST_DATABASE_URL` интеграционные проверки пропускаются.

Можно проверить отдельно запущенный тестовый сервер:

```bash
export USER_API_BASE_URL='http://localhost:3000/api/v1'
export USER_API_DATABASE_URL='postgres://messenger_test:messenger_test@localhost:55432/messenger_test?sslmode=disable'
go test -v ./tests/integration -run '^Test(User|Message)' -timeout 2m
```

Обе переменные должны относиться к одному тестовому экземпляру. Тестовые
пользователи имеют уникальный префикс и удаляются после прогона.
