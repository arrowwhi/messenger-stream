# Клиент WebSocket (`@/ws`)

Одно соединение на вкладку: подключение, пульс, переподключение, раздача кадров
подписчикам и команды с подтверждением. Протокол — [`api/PROTOCOL.md`](../../../api/PROTOCOL.md),
кадры и их типы — только из `@/api/generated/ws` (своих типов кадров клиент не заводит).

**Кто чем пользуется.**

- Экраны чатов `@/ws` напрямую не импортируют: они ходят через фасад `shared/realtime`,
  которому клиент отдаёт кадры через `wsRealtimeSource` (`realtimeSource.ts`).
- Движок звонков — через узкий канал `callChannel` (только кадры `call.*`).
- Соединение открывает и закрывает сессия (`app/session/sessionEffects.ts`): вход →
  `ws.connectUser()`, выход → `ws.disconnect()`. Гостя подключает экран гостя:
  `ws.connectGuest(guestToken)`.

**Ограничение: гость и пользователь делят один экземпляр клиента.** Соединение на
вкладку одно: `connectGuest` в той же вкладке закрывает соединение пользователя, а
`ws.disconnect()` при закрытии сессии (выход, 401, 4401) обрывает гостевое. Экран гостя
должен это учитывать — как именно, решится вместе с экраном гостя.

## Подписка

```ts
import { ws, useWsEvent, useWsReady, useWsStatus } from '@/ws'

const off = ws.on('call.ring', (p) => showIncoming(p.call_id, p.from)) // p — CallRingPayload
off() // отписка

ws.onReady((ready, { recovered }) => {
  if (recovered) reloadFromRest() // события за время обрыва потеряны
})

// В компонентах — хуки; обработчик держится в ref, подписка не пересоздаётся.
useWsEvent('call.ended', (p) => closeCallUi(p.reason))
useWsReady((ready, info) => …)
const status = useWsStatus() // { kind: 'open' } | { kind: 'reconnecting', attempt, nextAt } | …
```

**Гарантии.**

- Кадры доставляются синхронно и строго в порядке провода; исключение одного подписчика
  пишется в консоль и не мешает остальным.
- `onReady` вызывается на каждый `ready`: `recovered: false` — первый после `connect*`,
  `true` — после каждого восстановления связи. В этот момент статус уже `open`, так что
  `request('call.join', …)` можно слать прямо из обработчика.
- Доставка — не более одного раза: после `recovered: true` перечитайте своё по REST
  (api/PROTOCOL.md, раздел 2).
- Битый JSON и неизвестный тип кадра клиент пропускает (в dev — `console.warn`).

## Отправка

```ts
ws.send({ type: 'typing', payload: { chat_id: 10 } }) // эфемерный кадр → boolean
```

`send` работает только в статусе `open`; иначе возвращает `false`. Очереди нет: кадр,
не ушедший сейчас, потерян (так задумано — всё долговечное идёт через REST).

```ts
import { isWsRequestError, ws } from '@/ws'

try {
  const ack = await ws.request('call.join', { chat_id: 10 }) // { id, call_id? }
} catch (e) {
  if (isWsRequestError(e, 'room_full')) showRoomFull()
  // e.code: код сервера (WsErrorCode) или 'disconnected' / 'timeout'; e.message — по-русски
}
```

`request` сам ставит `id` и ждёт `ack` или `error` с тем же `id` (по умолчанию 10 с,
`{ timeoutMs }`). Нет соединения или оно оборвалось до ответа — немедленный reject с
кодом `disconnected`. `error` без `id` приходит подписчикам `ws.on('error', …)`; `error` с `id`, которого никто не ждёт (опоздал после тайм-аута), подписчикам не рассылается.

## Статусы и коды закрытия

| Статус                           | Когда                                                                               |
| -------------------------------- | ----------------------------------------------------------------------------------- |
| `idle`                           | не подключались или `disconnect()`                                                  |
| `connecting`                     | первое подключение после `connect*`, ждём `ready`                                   |
| `open`                           | пришёл `ready` (не раньше)                                                          |
| `reconnecting {attempt, nextAt}` | ждём повтора (`nextAt` — время попытки, `null` — попытка идёт)                      |
| `offline`                        | `navigator.onLine === false`: повторы на паузе, по событию `online` — попытка сразу |
| `closed {reason}`                | сервер закрыл так, что повторять нельзя                                             |

| Код                                                     | Что делает клиент                                                                                                                                               |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `4401`                                                  | без повтора, `closed {reason: 'auth'}`, у пользователя вызывает `onAuthLost` (сессия сбрасывается, экран входа, тост «Сессия истекла»); у гостя — только статус |
| `4409`                                                  | без повтора, `closed {reason: 'replaced'}` (гость открыл второе соединение)                                                                                     |
| `4429`                                                  | повтор не раньше чем через 10 с                                                                                                                                 |
| `4408`, `1000`, `1001`, `1006`, `1008`, `1009`, `1011`… | обычный повтор                                                                                                                                                  |

Повторы — экспонента 1, 2, 4… с с джиттером (верхняя половина интервала), потолок 30 с;
счётчик сбрасывается после `ready`. В скрытой вкладке повторы не останавливаются —
чтобы не пропустить входящий вызов.

**Пульс.** `ping` каждые 25 с; если после `ping` 10 с не пришло ни одного кадра,
соединение считается мёртвым и переоткрывается. Внеочередная проверка (немедленный
`ping`, а при ожидании повтора — попытка сразу): вкладка стала видимой, пришло событие
`online`, ноутбук проснулся (разрыв между тиками таймера больше 10 с).

## Звонки: `callChannel`

```ts
import { callChannel } from '@/ws'

callChannel.on('call.signal', (p) => …) // только call.* кадры сервера
callChannel.onReady((ready, { recovered }) => …)
callChannel.send({ type: 'call.media', payload: { call_id, muted, mic_available } }) // → boolean
await callChannel.request('call.join', { chat_id }) // только call.* команды
callChannel.status(); callChannel.subscribeStatus((s) => …)
```

Движок (`web/src/rtc`) `@/ws` не импортирует: у него свой структурный интерфейс
`SignalingChannel`, которому `callChannel` соответствует без адаптера (это проверяет
`callChannel.test.ts`).

## Чаты: `wsRealtimeSource`

Источник для `shared/realtime` (Ф4): `subscribe(fn(frame, {recovered}))` — все
кадры-события по порядку (`ready`, `message.*`, `chat.*`, `call.*`, `error` без `id`);
`send(frame) → boolean`; `status()` / `onStatus(fn)` — `open` → `'online'`, всё прочее →
`'reconnecting'`. Подключается одной строкой в `sessionEffects.ts`:
`connectRealtimeSource(wsRealtimeSource)`. «Печатает…» (троттлинг `typing` раз в 3 с и
гашение через 5 с) живёт в фасаде `shared/realtime`, не здесь.

## Подставной сервер (`npm run dev:mock`)

`src/mocks/ws/` подменяет `globalThis.WebSocket` для `/ws` и `/ws/guest` (остальные адреса,
в том числе HMR Vite, идут в настоящий WebSocket). Клиент про моки не знает. Подставной
сервер слушает `mocks/bus.ts` и строит кадры глазами `db.currentUserId()`: сообщение,
реакция, прочтение, создание/изменение/удаление чата; `db.reset` — обрыв и новый `ready`;
выход пользователя — закрытие 4401. На `ping` отвечает `pong`, на команды с `id` — `ack`
или `error`. Команды `call.*` пользователя ведёт `mocks/ws/calls.ts`: комнаты `MockRoom`
(`rtc/dev/room.ts`) по чатам, общие для вкладок через Web Lock + `BroadcastChannel` — вкладки
с разными пользователями звонят друг другу (группа, личный вызов, `busy`, `no_answer`,
`call.summary`, `ready.calls` / `ready.ringing`, `call.chat`). Кадры сокета доставляются по
одному на задачу, как у настоящего WebSocket. У гостя звонков в подставном мире нет.

Внизу справа — dev-панель: статус соединения и кнопки сценариев (собеседник написал,
реакция, прочитал, печатает, входящий вызов, обрыв 1006, сессия 4401, лимит 4429, гость,
гость с неверным токеном, вернуться к пользователю, транспорт). То же из консоли:

```js
__ws.status() // { kind: 'open' }
__ws.scenarios.peerMessage() // собеседник пишет в открытый (или верхний) чат
__ws.scenarios.drop() // обрыв 1006 → reconnecting → open (recovered: true)
__ws.scenarios.authLost() // 4401 → экран входа с тостом «Сессия истекла»
__ws.scenarios.incomingCall() // call.ring в личном чате (вызывающий — «призрак», без комнаты)
__ws.transport.set('real') // настоящий WebSocket через прокси Vite (перезагрузит страницу)
```

В прод-сборку подставной код не попадает: его единственный вход — `main.tsx` под
`import.meta.env.DEV && VITE_MOCK === '1'`.

## Тесты

`npm test` (vitest, без сети): автомат и коды закрытия (`client.test.ts`), задержки
(`policy.test.ts`), разбор кадров (`frames.test.ts`), формы для соседей
(`callChannel.test.ts`).
