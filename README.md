# Stream

Закрытый мессенджер для друзей: личные и групповые чаты, голосовые звонки до 5 человек напрямую между браузерами и показ экрана. Один сервис на Go (REST, WebSocket, встроенный фронтенд на React), PostgreSQL, выкатка через Coolify готового образа из GHCR.

- Что строим и этапы — [`PLAN.md`](PLAN.md)
- Интерфейс и дизайн-система — [`DESIGN.md`](DESIGN.md)
- Устройство системы — [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)

Готово: этап 0 (каркас сервиса, миграции, `/healthz` и `/ready`, страница-заглушка) и бэкенд аккаунтов этапа 1 — регистрация по инвайту, вход, сессии в cookie, профиль, инвайты, список пользователей, команды администратора. Остальные операции API отвечают `501`.

## Что нужно

- Go 1.27
- Node.js 24 (npm)
- Docker с Docker Compose
- Для разработки: `make tools` (gofumpt, air) и [golangci-lint v2](https://golangci-lint.run/welcome/install/) (CI использует v2.15.0)

## Запуск в Docker

```bash
make up            # postgres + приложение, http://localhost:8080
make logs          # логи приложения
make down          # остановить (данные базы остаются в volume)
docker compose down -v   # остановить и удалить данные
```

Если порты заняты: `APP_PORT=8081 POSTGRES_PORT=5433 make up`.

## Режим разработки

```bash
cp .env.example .env
make compose-infra   # только postgres на localhost:5432
make dev             # бэкенд с hot reload на :8080 (или make run — без hot reload)
make web             # в другом терминале: Vite на http://localhost:5173
```

Vite проксирует `/api`, `/ws`, `/healthz` и `/ready` на `:8080`, поэтому фронтенд открывается с адреса Vite. На `:8080` без сборки фронтенда вместо страницы будет текст «Фронтенд не собран» — API при этом работает. `make build` собирает фронтенд и бинарник `bin/app` со встроенными файлами.

Миграции применяются автоматически при старте сервиса. Новая миграция — файл `migrations/NNNNN_описание.sql` с секциями `-- +goose Up` и `-- +goose Down`.

## Команды

| Команда | Что делает |
|---|---|
| `make run` | запустить сервис (`go run`, читает `.env`) |
| `make dev` | бэкенд с hot reload (air) |
| `make web` | Vite dev-сервер фронтенда |
| `make build` | собрать фронтенд и бинарник `bin/app` с версией в ldflags |
| `make test` | unit-тесты Go (`-race`, без Docker) |
| `make test-integration` | интеграционные тесты (testcontainers, нужен Docker) |
| `make lint` | golangci-lint |
| `make fmt` | gofumpt + prettier |
| `make docker` | собрать образ |
| `make up` / `make down` | поднять / остановить окружение в Docker |
| `make compose-infra` | поднять только postgres |
| `make tools` | установить gofumpt и air |
| `make mocks` | перегенерировать моки портов для unit-тестов (`go generate`) |
| `make e2e` | сквозные тесты Playwright с нуля: сборки, стенд в Docker, прогон, уборка (только вручную, [`e2e/README.md`](e2e/README.md)) |
| `make e2e-stand` / `make e2e-clean` | поднять / убрать стенд e2e отдельно |

Фронтенд (`cd web`): `npm run dev`, `npm run build`, `npm run lint`, `npm run typecheck`, `npm run format`, `npm run format:check`.

Подкоманды бинарника: `app` или `app serve` — запустить сервис; `app healthcheck` — проверить `/healthz` запущенного сервиса (используется в `HEALTHCHECK` образа); `app version` — версия; `app admin …` — команды администратора (ниже).

## Администратор

Регистрация — только по инвайту, поэтому первый аккаунт создаётся командой, а забытый пароль сбрасывает администратор:

```bash
app admin create-user -login anna -name "Анна Смирнова" [-email anna@example.org]
app admin reset-password -login anna    # меняет пароль и закрывает все сессии пользователя
```

Пароль спрашивается с терминала без эха и дважды; если stdin не терминал — читается одна строка из stdin (`printf '%s\n' "$PASS" | app admin …`). Флагом, аргументом или переменной окружения пароль не передаётся и в лог не пишется. Команды читают ту же конфигурацию (`POSTGRES_DSN`, `.env`), но не запускают HTTP и миграции: схему создаёт первый запуск сервиса.

Локально: `go run ./cmd/app admin create-user …`. В Docker (`make up`): `docker compose exec app /app admin create-user …` (с `-T` и перенаправлением stdin — для пароля из файла или pipe). В Coolify — через терминал контейнера.

## Сессии и защита от CSRF

- Сессия — cookie `stream_session=<токен>; Path=/; HttpOnly; SameSite=Lax; Max-Age=2592000` (30 дней), `Secure` — когда `PUBLIC_URL` начинается с `https`. В базе только SHA-256 токена. Сессия продлевается не чаще раза в сутки, cookie при этом выставляется заново; просроченные удаляются фоном раз в час.
- Изменяющие запросы (`POST`/`PUT`/`PATCH`/`DELETE` под `/api`) обязаны нести заголовок `Origin`, равный origin `PUBLIC_URL`, иначе `403 origin_invalid` (в том числе без заголовка). В dev без `PUBLIC_URL` Origin сверяется с `Host` запроса — работает и на `:8080`, и через прокси Vite на `:5173`. Для `curl` добавляйте `-H 'Origin: http://localhost:8080'`.

## Выкатка

Образ собирается в GitHub Actions, а не на сервере. При пуше в `main`, когда прошли все проверки, задание `publish` в [`ci.yml`](.github/workflows/ci.yml) публикует образ в GHCR с тегами `ghcr.io/arrowwhi/messenger-stream:latest` и `ghcr.io/arrowwhi/messenger-stream:<sha коммита>` и вызывает API Coolify. Coolify скачивает готовый образ `latest` и перезапускает контейнер.

- Нужен секрет репозитория `COOLIFY_TOKEN` — токен API Coolify; без него задание `publish` падает.
- Пакет `messenger-stream` в GHCR должен быть публичным: Coolify скачивает образ без учётных данных.
- Здоровье проверяет встроенный в образ `HEALTHCHECK` (`/app healthcheck`). Проверка здоровья Coolify выключена: в distroless нет ни оболочки, ни curl.
- Откат — сменить в настройках приложения Coolify тег образа с `latest` на sha предыдущего рабочего коммита и передеплоить. После устранения проблемы тег нужно вернуть на `latest`: иначе следующие пуши будут публиковать образ, задание `publish` будет зелёным, а прод останется на старом sha.

Подробнее — в [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md#9-сборка-и-выкатка).

## Переменные окружения

Полный список с комментариями — в [`.env.example`](.env.example). Переменные процесса важнее `.env`; ошибки конфигурации выводятся все сразу.

| Переменная | По умолчанию | Смысл |
|---|---|---|
| `POSTGRES_DSN` | — | **обязательная**, строка подключения к PostgreSQL |
| `APP_ENV` | `dev` | `dev` — читаемые логи, `prod` — JSON (в образе — `prod`) |
| `LOG_LEVEL` | `info` | `debug` \| `info` \| `warn` \| `error` |
| `HTTP_HOST` | `0.0.0.0` | адрес HTTP-сервера |
| `HTTP_PORT` | `8080` | порт HTTP-сервера |
| `PUBLIC_URL` | — | внешний адрес (`https://…`): эталон проверки `Origin`, `Secure` у cookie. **Обязателен в prod** и должен быть `https`; в dev может быть пустым |
| `SHUTDOWN_TIMEOUT` | `15s` | сколько ждать текущие запросы при остановке |
| `POSTGRES_MAX_CONNS` / `POSTGRES_MIN_CONNS` | `5` / `1` | размер пула соединений; `POSTGRES_MAX_CONNS` не меньше 2 (миграции при старте держат одно соединение под блокировку и берут второе) |
| `POSTGRES_SLOW_QUERY_THRESHOLD` | `200ms` | запросы дольше — в лог (только SQL); `0` — выключено |
| `GOMEMLIMIT` | `96MiB` в образе | мягкий лимит памяти Go-рантайма — важно на сервере с 1,9 ГБ |

Будущие (пока не читаются): `TURN_URLS` и `TURN_SECRET` (этап 4). Срок сессии фиксирован — 30 дней.
