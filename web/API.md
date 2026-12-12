# Клиент REST: памятка для авторов экранов

Клиент — `src/api`, сессия — `src/entities/session`, подставной сервер — `src/mocks`.
Источник правды о запросах и ответах — `api/openapi.yaml`; типы берутся из
`src/api/generated/rest.ts`, своих типов запросов и ответов клиент не заводит.

## Вызов операции

У каждой операции контракта есть функция `api.<область>.<действие>`; последний аргумент —
`{ signal, guestToken, timeoutMs }`. Типы аргументов и результата — из контракта
(`S['Chat']`, `S['Message']`…).

```tsx
import { useEffect, useState } from 'react'
import { api, isAborted } from '../../api'
import type { S } from '../../api'

function ChatTitle({ chatId }: { chatId: number }) {
  const [chat, setChat] = useState<S['Chat'] | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    api.chats
      .get(chatId, { signal: controller.signal })
      .then(setChat)
      .catch((e) => {
        if (isAborted(e)) return // экран ушёл — это не ошибка
        // показать ошибку
      })
    return () => controller.abort()
  }, [chatId])

  return <h1>{chat?.title ?? chat?.peer?.name}</h1>
}
```

Области: `auth`, `me`, `invites`, `users`, `chats`, `members`, `messages`, `reactions`,
`read`, `calls` (`iceServers`, `guestLink.get/create/revoke`), `guest`. Подсказки по
каждой функции — в JSDoc (`src/api/<область>.ts`).

## Ошибки

Все функции бросают только `ApiError` (`status`, `code`, `message`, `fields?`, `retryAfter?`).
`message` — текст сервера на русском, его можно показывать.

```ts
import { fieldErrors, isApiError } from '../../api'

try {
  await api.auth.register(form)
} catch (e) {
  if (isApiError(e, 'invite_invalid')) return showInviteInvalid()
  const fields = fieldErrors(e) // { login: 'taken', password: 'too_short' }
  if (isApiError(e, 'rate_limited')) showToast(`Повторите через ${e.retryAfter} с`)
}
```

Кроме кодов контракта (`ErrorCode`): `network` — запрос не дошёл или сервер не ответил
вовремя, `aborted` — отменён через `signal` (обычно игнорируется, `isAborted(e)`),
`http_error` — ответ не в формате контракта. У 429 `retryAfter` (секунды) берётся из тела
или заголовка `Retry-After`.

## Таймаут

У каждого запроса `api.*` есть таймаут: `DEFAULT_TIMEOUT_MS` (15 с) на весь ответ —
заголовки и тело. Не уложился — `ApiError` с кодом `network` («Сервер не отвечает»),
как при обрыве связи, поэтому `withRetry` и очередь отправки сообщений повторяют такой
запрос (с тем же `client_id`), а не ждут вечно. Свой срок — `{ timeoutMs: 30_000 }`,
без таймаута — `{ timeoutMs: 0 }`. Отмена через `signal` по-прежнему даёт `aborted`.
`request` (`/ready`) таймаута не ставит.

## Отправка сообщения и повторы

`api.messages.send(chatId, { text, reply_to_id? })` сам создаёт `client_id`. Для повторов
`client_id` создаётся **до** `withRetry` и не меняется — тогда повтор вернёт то же
сообщение (сервер ответит 200), а не дубль:

```ts
import { api, createClientId, withRetry } from '../../api'

const clientId = createClientId() // сохраните и в черновике «не отправлено»
const message = await withRetry(() => api.messages.send(chatId, { text, client_id: clientId }), {
  signal,
})
```

`withRetry` повторяет только при `network`, 5xx и 429 (с учётом `retryAfter`),
с экспоненциальной паузой (по умолчанию 3 повтора от 500 мс). С таймаутом 15 с запрос к
зависшему серверу сдаётся с `network` примерно через минуту (4 попытки). Повторять можно
только идемпотентные вызовы: GET, PUT, DELETE и `sendMessage` с тем же `client_id`.

## Пагинация

Списки (`chats.list`, `users.search`, `invites.list`) — курсор `next_cursor`:

```ts
import { collectAll, makePager } from '../../api'

const pager = makePager((cursor, signal) => api.chats.list({ cursor }, { signal }))
const firstPage = await pager.next(signal) // дальше pager.next(), пока !pager.done
const everyone = await collectAll((cursor, signal) => api.users.search({ cursor }, { signal }))
```

История — по id, `items` всегда по возрастанию id; курсоры `before | after | around`
взаимоисключающие (это проверяет и тип):

```ts
import { historyEdges, mergeById } from '../../api'

const page = await api.messages.list(chatId, { around: chat.my_last_read_message_id })
let items = page.items
const { older } = historyEdges(items, page) // { before: минимальный id } или null — начало
if (older) {
  const prev = await api.messages.list(chatId, { ...older, limit: 50 })
  items = mergeById(items, prev.items) // без дублей, по возрастанию id
}
```

## Сессия

```ts
import { useSessionStore } from '../../entities/session'

const status = useSessionStore((s) => s.status) // 'unknown' | 'authenticated' | 'anonymous'
await useSessionStore.getState().login({ login, password })
```

Действия: `bootstrap(signal?)` (GET /api/me при старте: 401 → `anonymous`), `login`,
`register`, `logout`, `updateProfile`, `reset`. Ответ 401 `unauthorized` (кроме
запросов гостя с `guestToken`) сбрасывает хранилище в `anonymous`; на экран входа
переводит страж маршрутов по `status`. Исключение — запоздавший 401 на запрос, начатый до
последнего успешного входа или регистрации (ушёл ещё без cookie): он сессию не трогает.
Своим подписчикам `onUnauthorized((info) => …)` передаёт `info.requestSeq`, сравнить его
можно с `lastRequestSeq()`, запомненным в нужный момент. `invalid_credentials` при входе сессию не трогает.

Охрана маршрутов — `src/app/guards` и `src/app/session/SessionGate.tsx`: `SessionGate`
один раз вызывает `bootstrap()` и, пока статус `unknown`, показывает экран ожидания;
`RequireAuth` ведёт гостя на `/login?next=<путь>`, `RequireAnonymous` уводит вошедшего с
входа и регистрации на `next` (только внутренний путь) или в `/chats`. Экраны сами никуда
не переходят после входа, выхода или 401 — достаточно изменить `status`. `/g/:token`,
`/__ui` и 404 от сессии не зависят.

Побочные эффекты сессии — только в `src/app/session/sessionEffects.ts`:
`onSessionOpened(user)` (переход в `authenticated`) и `onSessionClosed()` (уход из него).
Здесь подключается WebSocket: `ws.connectUser()` и `ws.disconnect()`, а потерю авторизации
по WebSocket сообщает `ws.onAuthLost(() => useSessionStore.getState().reset())`. Там же
тост «Сессия истекла» при 401 (после выхода кнопкой его нет).

## Подставной сервер

`npm run dev:mock` — фронтенд без Go-сервиса, данные из `src/mocks/data/seed.ts`.
Пользователи: `anna`, `oleg`, `maria`, `dmitry`, `katya`, `sergey`, `lena`, `pavel`;
пароль у всех `mock-stream-2026` (тестовый). Активные инвайты для регистрации:
`mK3vQ9xZ2pLwR7tY`, `Tz5Wf0Gk7Ry2Mx9P`.

В консоли браузера — `window.__stream = { api, session, mock, db, bus }`:

```js
await __stream.session.getState().login({ login: 'anna', password: 'mock-stream-2026' })
__stream.mock.set({ delay: [300, 1500] }) // задержка, мс
__stream.mock.set({ scenario: 'empty' }) // 'default' | 'empty' | 'long-history'
__stream.mock.set({ offline: true }) // все запросы — сетевая ошибка
__stream.mock.set({ fail: [{ op: 'sendMessage', code: 'internal', times: 1 }] })
__stream.mock.set({ fail: [{ op: '*', code: 'unauthorized' }] }) // до mock.reset()
__stream.mock.reset() // переключатели по умолчанию
```

Переключатели хранятся в `localStorage` (`stream.mock.controls`), вход — в
`sessionStorage` (так имитируется cookie). Статус принудительной ошибки выводится из
кода (`rate_limited` → 429 с `retry_after`).

Звонков в подставном мире нет: гостевая ссылка из звонка (`/api/chats/{id}/call/guest-link`)
отвечает `403 not_in_call`; ICE отдаёт заглушки и принимает любой `Bearer`.

Гостевой вход (`src/mocks/guests.ts`) — ссылки с предсказуемыми токенами, открывать
`http://localhost:<порт>/g/<токен>` (звонки в `.env.mock` включены):

| Ссылка       | Что будет                                                             |
| ------------ | --------------------------------------------------------------------- |
| `/g/demo`    | идёт звонок «Поход вдоль реки», 3 участника; вход работает            |
| `/g/full`    | в звонке уже 5 человек — «Комната заполнена»                          |
| `/g/busy`    | превью показывает 1 свободное место, но вход отвечает `409 room_full` |
| `/g/revoked` | ссылку отозвали — `404 guest_link_invalid` («Ссылка не работает»)     |
| `/g/ended`   | звонок закончился — тоже `404 guest_link_invalid`                     |
| другой токен | `404 guest_link_invalid`                                              |

Вход: имя 1–32 символа после обрезки (иначе `422`), 10 попыток в минуту (`429`).
Выданный `guest_token` принимает подставной `/ws/guest` (`ready` с именем и звонком
сессии); сессии, отозванные и закончившиеся ссылки хранятся в `sessionStorage`
(`stream.mock.guests`), поэтому перезагрузка вкладки гостя возвращает в звонок. Сам
звонок гостя до адаптера Ф11 — подставной контроллер в браузере. Кнопки dev-панели WS:
«Гость: звонок закончился» (`call.ended` гостям `/g/demo`, затем закрытие `4401`; ссылка
и токены гаснут — повторное подключение тоже `4401`), «Гость: вышел сам (call.leave)»
(`call.leave` по `/ws/guest`, как его пошлёт адаптер Ф11: `call.peer.left {left}` о себе,
`ack`, закрытие `4401`, токен гаснет, ссылка жива — гость видит «Вы вышли»; кнопка «Выйти»
подставного контроллера завершает звонок локально, без кадров), «Гость: вытеснен 4409»,
«Гость: отозвать ссылку»
(вошедший остаётся, новый вход — 404), «Гость: сбросить ссылки»; то же —
`__ws.scenarios.guestCallEnded()` и т. д. `__stream.mock.reset()` тоже сбрасывает ссылки.
Ошибки по требованию: `__stream.mock.set({ fail: [{ op: 'createGuestSession', code: 'rate_limited', times: 1 }] })`.

WebSocket в подставном режиме тоже подставной (`src/mocks/ws`): кадры строятся из тех же
данных, внизу справа — dev-панель сценариев (собеседник написал, реакция, «печатает…»,
обрыв, 4401, 4429, входящий вызов, гость), в консоли — `window.__ws`. Подробно — в
`src/ws/README.md`.

Экраны чатов получают эти кадры через фасад `shared/realtime` (источник —
`wsRealtimeSource`, подключается в `app/session/sessionEffects.ts`). Ручные проверки:

```js
__ws.scenarios.peerTyping() // «печатает…» в открытом (или верхнем) чате
__ws.scenarios.peerMessage() // новое сообщение: чат поднимается, счётчик +1
__ws.scenarios.drop() // обрыв 1006: баннер «Нет соединения», затем ready {recovered: true}
// «Идёт звонок» (сценария в панели нет) — кадр call.summary напрямую:
const { sendToUser } = await import('/src/mocks/ws/server.ts')
sendToUser(__stream.db.currentUserId(), {
  type: 'call.summary',
  payload: {
    chat_id: 10,
    call: {
      call_id: crypto.randomUUID(),
      chat_id: 10,
      kind: 'direct',
      count: 2,
      capacity: 5,
      participants: [],
      started_at: new Date().toISOString(),
    },
  },
})
```

**Запросов не видно во вкладке Network**: подставной сервер работает в той же странице,
подменяя транспорт клиента (`setTransport`). Смотрите консоль — одна строка на запрос:
`[mock] POST /api/chats/10/messages → 201 (152 ms)` (без тел, паролей и текстов).

Почему не попадает в сборку: единственный вход — `main.tsx` под
`import.meta.env.DEV && VITE_MOCK === '1'`, в прод-сборке ветка вырезается вместе со
всем `src/mocks`. Из `src/api` и `src/entities` импортировать `src/mocks` нельзя.

## После `make gen`

Запустите `npm run typecheck` и чините то, на что он укажет. Typecheck ломается, если
операция появилась, исчезла, переименована или переехала (`ROUTES` в `src/api/contract.ts`,
проверка полноты в `src/api/index.ts`), если изменились параметры или тело (функции `api.*`
и места вызова) и если обработчик подставного сервера возвращает не ту форму ответа
(`src/mocks/rest/handlers.ts`).
