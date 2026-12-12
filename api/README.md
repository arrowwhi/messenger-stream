# Контракты API

Здесь — единственный источник правды о том, как фронтенд и бэкенд разговаривают: REST, WebSocket и общие модели. Код по обе стороны частично генерируется отсюда, остальное проверяется тестами на соответствие этим схемам.

Сейчас это **только контракты**: обработчиков, бизнес-логики и хаба WebSocket нет, сгенерированный интерфейс сервера в роутер не подключён — приложение работает как раньше (`/healthz`, `/ready`, фронтенд).

## Что где лежит

| Файл | Что | Формат |
|---|---|---|
| [`openapi.yaml`](openapi.yaml) | REST: все эндпоинты, ошибки, лимиты, пагинация, идемпотентность | OpenAPI 3.1 |
| [`schemas/*.yaml`](schemas) | общие модели REST и WebSocket: `User`, `Chat`, `Message`, `SystemEvent`, `CallSummary`, `CallState`… — один файл на модель | JSON Schema 2020-12 (как в OpenAPI 3.1) |
| [`ws/protocol.yaml`](ws/protocol.yaml) | все кадры WebSocket: конверт, `Server*` (24) и `Client*` (14) | JSON Schema draft-07 |
| [`asyncapi.yaml`](asyncapi.yaml) | каналы `/ws` и `/ws/guest`, кто что шлёт, примеры каждого кадра | AsyncAPI 3.0 (payload — ссылки на `ws/protocol.yaml`) |
| [`PROTOCOL.md`](PROTOCOL.md) | прозой: гарантии, переподключение, машины состояний звонков, mesh, показ экрана, гости | Markdown + mermaid |
| [`oapi-codegen.yaml`](oapi-codegen.yaml) | настройки генерации Go | |
| [`redocly.yaml`](redocly.yaml) | правила линтера OpenAPI | |

### Как читать

1. Начните с описания в шапке `openapi.yaml`: аутентификация (cookie `stream_session`, гость — `Authorization: Bearer`), проверка `Origin`, формат ошибки `{error: {code, message, fields}}`, лимиты длины и частоты, курсоры, `client_id`.
2. Модели — `schemas/`; у каждой есть описание полей и `examples`. Удобнее всего смотреть в Redocly: `npx @redocly/cli preview-docs api/openapi.yaml` (или любой редактор OpenAPI 3.1).
3. WebSocket — сначала [`PROTOCOL.md`](PROTOCOL.md), потом примеры кадров в `asyncapi.yaml` (`npx @asyncapi/cli start studio api/asyncapi.yaml`), точный формат — `ws/protocol.yaml`.

### Адреса вне спецификации

| Адрес | Что |
|---|---|
| `GET /healthz`, `GET /ready` | проверки здоровья (этап 0, отдаёт инфраструктура) |
| `GET /ws` | WebSocket пользователя (cookie сессии) |
| `GET /ws/guest` | WebSocket гостя (первым кадром `guest.auth`) |
| `/register/<код>`, `/g/<токен>` и остальные не-`/api` пути | страницы SPA; данные для них — `GET /api/invites/by-code/{code}` и `GET /api/guest/{token}` |

## Что сгенерировано, а что написано руками

| Что | Где | Как |
|---|---|---|
| Интерфейс сервера chi (strict-server), типы запросов и ответов REST | `internal/transport/http/dto/api.gen.go` | **генерируется** oapi-codegen v2.9.0 |
| Типы TypeScript для REST | `web/src/api/generated/rest.ts` | **генерируется** openapi-typescript |
| Типы TypeScript для WebSocket | `web/src/api/generated/ws.ts` | **генерируется** json-schema-to-typescript |
| Мапперы домен → DTO REST | `internal/transport/http/converter` | руками; тесты проверяют выход по схемам из `api/` |
| DTO кадров WebSocket | `internal/transport/ws/dto` | руками, переиспользуют типы из `http/dto`; контрактный тест: образец каждого кадра проходит `ws/protocol.yaml`, и каждый кадр схемы покрыт образцом |
| Мапперы домен → DTO WebSocket | `internal/transport/ws/converter` | руками |
| Доменные модели и правила (длины, нормализация, комната звонка) | `internal/domain/{user,chat,call,field}` | руками, без зависимостей и тегов |
| Схема базы | `migrations/00002_schema.sql` | руками |
| Проверка по JSON Schema в тестах | `internal/transport/schematest` | руками (`santhosh-tekuri/jsonschema`) |

Сгенерированные файлы коммитятся, не правятся руками и исключены из линтеров (golangci-lint пропускает `*.gen.go`; ESLint и Prettier — `web/src/api/generated`).

## Как перегенерировать

```sh
make gen        # Go (bundle Redocly → oapi-codegen) и TypeScript (npm run gen:api в web/)
make gen-check  # то же + падает, если сгенерированное отличается от закоммиченного (CI)
make api-lint   # Redocly lint openapi.yaml + AsyncAPI validate asyncapi.yaml
make test       # в том числе контрактные тесты по схемам
```

Порядок правки контракта: схема в `api/` → `make gen` → поправить мапперы и DTO WebSocket, пока не пройдут `make test` и `npm run typecheck` → закоммитить всё вместе. Версии генераторов и CLI закреплены в `Makefile` и `web/package.json`; телеметрия CLI выключена.

## Решения

- **OpenAPI 3.1, а не 3.0.** 3.1 — это обычная JSON Schema 2020-12: `null` пишется как тип (`[string, 'null']`), есть `const`, `examples`. Те же файлы `schemas/*.yaml` без переделки подключаются и в WebSocket-схему, и в тестовый валидатор, и в генераторы TS. oapi-codegen v2.9.0 3.1 понимает (nullable → указатель); проверено на всех моделях.
- **Bundle перед oapi-codegen.** oapi-codegen не даёт имён схемам из соседних файлов (встраивает анонимные структуры) и не понимает `$defs` во внешних файлах. Поэтому `make gen-go` сначала собирает `openapi.yaml` в один файл (`redocly bundle` → `tmp/openapi.bundle.yaml`, имена компонентов = имена файлов), затем генерирует. Из-за этого один файл на модель.
- **strict-server.** Обработчик получает разобранный запрос и возвращает типизированный ответ (`SendMessage200JSONResponse` — уже было, `SendMessage201JSONResponse` — создано); заголовки `Set-Cookie` и `Retry-After` — поля ответа. Ошибки, которые нельзя описать в спецификации (не тот JSON), отдаются через обработчики ошибок strict-сервера в общем формате.
- **`SystemEvent` — `oneOf` без `discriminator`.** Ветки различаются полем `event` с `const`. С `discriminator` Redocly (ajv) не валидирует примеры с `Message.system: null`, а генераторам он не нужен: oapi-codegen даёт union с методами `As*`/`From*`, TS — объединение типов, различимое по `event`.
- **WebSocket: JSON Schema draft-07 + AsyncAPI 3.0.** AsyncAPI CLI корректно разбирает payload-схемы draft-07 (`schemaFormat: application/schema+json;version=draft-07`); json-schema-to-typescript тоже ориентирован на draft-07. Общие модели берутся из `schemas/` по `$ref`. AsyncAPI CLI **не** проверяет `examples` по таким схемам — это делает Go-тест `TestAsyncAPIExamplesMatchSchema`.
- **DTO WebSocket написаны руками.** Генератора Go для AsyncAPI 3.0 уровня oapi-codegen нет; кадров немного, а соответствие схеме проверяет контрактный тест (образец каждого кадра валидируется, каждый кадр схемы покрыт, константы `type` совпадают). Модели, общие с REST (`Message`, `Chat`, `CallPeer`…), берутся из `http/dto`; `CallState` и `CallChatMessage` описаны в `ws/dto`, потому что REST на них не ссылается и oapi-codegen их не генерирует.
- **Все схемы закрыты** (`additionalProperties: false`): лишнее поле в ответе — ошибка контрактного теста, а не молчаливое расширение API.
- **openapi-typescript и TypeScript 6.** У openapi-typescript 7 peer-зависимость `typescript@^5`; в `web/package.json` — `overrides`, чтобы он использовал TS проекта (6.0). Генерация работает.
- **Линтеры спецификаций не в зависимостях `web/`.** Redocly и AsyncAPI CLI тяжёлые и нужны только для `make api-lint`/`make gen` — запускаются через `npx` с закреплённой версией, чтобы `npm ci` в Dockerfile оставался лёгким.
- **Курсор истории и «прочитано» — по id, поэтому id в чате растут в порядке фиксации.** Сама по себе последовательность этого не гарантирует: параллельные вставки в один чат могут закоммититься в обратном порядке, и `after=<id>` или указатель прочтения пропустят сообщение. Правило контракта: вставка сообщения сериализуется по чату — в одной транзакции `SELECT … FROM chats WHERE id = $1 FOR UPDATE`, затем `INSERT`, затем `last_message_id = GREATEST(last_message_id, id)`. Описано в `openapi.yaml` (пагинация, `sendMessage`), `PROTOCOL.md` (раздел 2) и `docs/ARCHITECTURE.md` (раздел 5); реализует репозиторий.
- **Миграция**: `bigint generated always as identity` (как в разделе 5 `docs/ARCHITECTURE.md`); личный чат — упорядоченная пара `direct_user_lo < direct_user_hi` с уникальностью; одна реакция пользователя на сообщение (PK `(message_id, user_id)`); набор эмодзи и виды системных событий закреплены `CHECK`; `last_message_id` для сортировки списка чатов.

### Отличия от плана

- `GET /api/invites/{code}` → **`GET /api/invites/by-code/{code}`**: путь `/api/invites/{code}` совпадает по форме с `DELETE /api/invites/{invite_id}` (ошибка Redocly `no-identical-paths`; chi тоже не допускает разные имена параметра в одном сегменте).
- `GET /api/users` дополнительно принимает **`ids`** — профили по списку id. Иначе негде взять имя автора старого сообщения, который уже вышел из группы, поставивших реакцию и пользователей из `user_ids` системных сообщений.
- `call.state` приходит звонящему повторно, когда личный вызов приняли (`ringing` → `active`, `started_at` = момент принятия): по нему клиент переключает экран D1 → D3 и запускает таймер.

## Покрытие экранов DESIGN.md

| Экран | REST | WebSocket |
|---|---|---|
| A1 Вход | `POST /api/auth/login` (`invalid_credentials`, 429) | — |
| A2 Регистрация по инвайту | `GET /api/invites/by-code/{code}` (кто пригласил), `POST /api/auth/register` (`fields`: `login_taken`, `too_short`…) | — |
| A3 Недействительный инвайт | `GET /api/invites/by-code/{code}` → `404 invite_invalid` | — |
| B1 Основной экран, личный чат | `GET /api/me`, `GET /api/chats`, `GET /api/chats/{id}/messages`, `POST …/messages`, `POST …/read` | `ready`, `message.new`, `chat.read`, `chat.typing`, `typing` |
| B2 Чат не выбран | `GET /api/chats` | — |
| B3 Нет чатов | `GET /api/chats` → пусто | `chat.created` |
| B4 Загрузка | все списки | — |
| B5 Нет соединения | восстановление по разделу 2 `PROTOCOL.md` | закрытие, `ping`/`pong`, повторный `ready` |
| B6 Пустой чат | `POST /api/chats/direct` (чат без сообщений), `Chat.last_message: null` | — |
| B7 Групповой чат | `GET …/members`, `GET /api/users?ids=` (вышедшие авторы), `Message.system` | `message.new`, `call.summary` |
| B8 Ответ на сообщение | `POST …/messages {reply_to_id}`, `Message.reply_to`; переход к цитате — `GET …/messages?around=` | — |
| B9 Реакции | `PUT`/`DELETE /api/messages/{id}/reaction` | `message.reaction` |
| B10 История и непрочитанные | `GET …/messages?before/after/around`, `Chat.unread_count`, `my_last_read_message_id`, `POST …/read` | `chat.read` |
| B11 Сообщение не отправлено | `POST …/messages` с `client_id` (повтор безопасен) | — |
| B12 Новый чат | `GET /api/users?q=`, `POST /api/chats/direct` | `chat.created` |
| B13 Создание группы | `GET /api/users?q=`, `POST /api/chats/group` | `chat.created` |
| B14 Информация о группе — создатель | `GET /api/chats/{id}`, `GET …/members`, `PATCH /api/chats/{id}`, `DELETE …/members/{user_id}`, `POST …/owner` | `chat.updated` |
| B15 Информация о группе — участник | `GET …/members`, `DELETE …/members/{свой id}` (выйти; владелец при других участниках — `owner_must_transfer`, единственный участник — группа удаляется) | `chat.removed` |
| B16 Добавление участников | `GET /api/users?q=`, `POST …/members` | `chat.created` (новичку), `chat.updated` |
| B17 Подтверждения | те же действия, что в B14/B15 | — |
| C1 Настройки | `GET`/`PATCH /api/me`, `GET /api/invites`, `DELETE /api/invites/{id}`, `POST /api/auth/logout` | — |
| C2 Создание приглашения | `POST /api/invites` (`invite_limit`) | — |
| C3 Запрос уведомлений | — (разрешение браузера; триггер — `message.new`, `call.ring`) | `message.new`, `call.ring` |
| D1 Исходящий вызов | — | `call.invite` → `call.state {ringing}`, затем `ack`, `call.cancel`, `call.ended {declined, no_answer, busy}` |
| D2 Входящий вызов | — | `call.ring` (и в `ready.ringing`), `call.accept`, `call.decline`, `call.ended {cancelled, answered_elsewhere, declined_elsewhere}` |
| D3 Личный звонок | `GET /api/calls/ice` | `call.state {active}`, `call.signal`, `call.media`, `call.peer.updated`, `call.screen.*`, `call.leave`, `call.ended {hangup}` |
| D4 Пропущенный звонок в чате | системные `call_missed`, `call_ended` в `messages` | `message.new` |
| E1 Плашка «идёт звонок» | `Chat.call` (`CallSummary`) в `GET /api/chats` | `call.summary`, `ready.calls` |
| E2 Групповой звонок | `GET /api/calls/ice` | `call.join`, `call.state`, `call.peer.joined/updated/left`, `call.signal`, `call.media` |
| E3 Выбор устройства | — (только клиент) | `call.media` (если микрофон пропал) |
| E4 Показ экрана — зритель | — | `call.screen {peer_id}`, `CallState.screen_peer_id`, `call.signal` |
| E5 Показ экрана — показывающий | — | `call.screen.start` → `ack`/`error {screen_busy}`, `call.screen.stop` |
| E6 Свёрнутый звонок | — (только клиент) | — |
| E7 Комната заполнена | `CallSummary.count = capacity` | `error {room_full}` |
| E8 Нет доступа к микрофону | — | `call.media {mic_available: false}`, `CallPeer.mic_available` |
| E9 Потеря соединения | — | свой обрыв: повторный `call.join` за 30 с; чужой: `call.peer.updated {reconnecting}`, `call.peer.left {lost}` |
| E10 Выход и завершение | системное `call_ended` | `call.leave`, `call.peer.left`, `call.ended`, `call.summary {call: null}` |
| F1 Гостевая ссылка | `GET`/`POST`/`DELETE /api/chats/{id}/call/guest-link` | `call.guest_link`, `CallState.guest_link` |
| F2 Вход гостя | `GET /api/guest/{token}`, `POST /api/guest/{token}/session` | `/ws/guest`, `guest.auth`, `ready`, `call.join` |
| F3 Гостевая ссылка недействительна | `404 guest_link_invalid` | — |
| F4 Звонок глазами гостя | `GET /api/calls/ice` (Bearer) | как E2/E4, без `call.screen.start` и гостевой ссылки |
| F5 Временный чат звонка | — | `call.chat.send`, `call.chat`, `CallState.chat` |
| F6 Звонок закончился для гостя | — | `call.ended {ended}`, закрытие `4401` при повторном подключении |

## Пробелы в дизайне (решено в контракте, нужен ответ дизайна)

- **Нет текстов** системных сообщений «участник удалён», «группа переименована», «владелец сменился». Контракт их передаёт (`member_removed`, `group_renamed`, `owner_changed`), формулировки — за дизайном.
- **`call_ended` — одно событие** для личного и группового звонка (`duration_sec`); в группе автор — вышедший последним. Если дизайну нужны разные тексты, клиент различает по типу чата.
- **«Занят» против «Принять (текущий завершится)».** Правило в контракте: `busy` — только если у вызываемого другой *неотвеченный* вызов; если он *в звонке*, вызов приходит, а принятие выводит его из текущего (подробно — `PROTOCOL.md`, раздел 4).
- **Снятие и замена реакции** в дизайне не показаны. В контракте: одна реакция пользователя на сообщение, новая заменяет прежнюю (`PUT`), повторное нажатие на свою снимает (`DELETE`).
- **Пустой личный чат виден только создателю.** Собеседник узнаёт о чате с первым сообщением (`chat.created`). В дизайне это не описано.
- **F2: ссылка «см. вопросы»** ведёт в пустой раздел дизайна.
- **Показ экрана в личном звонке и изменение email** есть в дизайне, но не в PLAN.md. В контракте поддержаны (`call.screen.*` в личном звонке, `PATCH /api/me {email}`).

## Допущения

- Комната закрывается, когда в ней не осталось **пользователей**: гости одни её не удерживают (им — `call.ended {ended}`).
- Системные строки чата звонка (`joined`/`left`) пишутся только для гостей.
- При переподключении или входе со второй вкладки у участника **новый `peer_id`**; старое место уходит с `call.peer.left {replaced}`.
- `call.invite` всегда получает `ack {call_id}`; если вызываемый занят, следом приходит `call.ended {busy}`. `error {busy}` — у звонящего уже есть неотвеченный вызов или в этом чате уже идёт вызов/звонок.
- `PATCH /api/me {email: ""}` очищает email.
- **Не подтверждено владельцем.** Указатель прочтения нового участника группы (при `createGroupChat` и `addMembers`) ставится на последнее сообщение чата на момент добавления, включая системное `members_added`: история доступна, но не считается непрочитанной, чат открывается с конца.
- Пароль: не меньше 8 символов (как в DESIGN.md, «пароль короче 8»; `minLength: 8` в схеме совпадает с доменом) и не больше 72 байт в UTF-8 (предел bcrypt). Верхнюю границу проверяет только сервер: JSON Schema не умеет считать байты.
- Добавлены коды ошибок сверх плана: `origin_invalid`, `group_only`, `message_is_system`, `idempotency_conflict`.
- Место гостя занимается при `call.join`; `POST /api/guest/{token}/session` лишь предварительно проверяет `room_full`.
- `GET /api/users` (поиск) не возвращает самого пользователя.
- `ack` содержит `id` команды и `call_id` для `call.invite` и `call.join`; `id` в конверте команды необязателен.
- «Вежливый» участник perfect negotiation — с большим `peer_id` (байтовое сравнение строк).
- Удаление пользователей приложением не предусмотрено; внешние ключи в миграции рассчитаны на ручное удаление администратором (автор сообщения и владелец группы — `RESTRICT`).
