// Слой живых событий — единственный фасад, через который экраны получают кадры сервера
// (api/PROTOCOL.md, типы — @/api/generated/ws) и отправляют эфемерные кадры клиента.
//
//   realtime.on('message.new', ({ message }) => …)          → отписка
//   realtime.onReady((ready, { recovered }) => …)            → отписка; recovered — после обрыва
//   realtime.send(frame)                                      → false без соединения
//   realtime.status() / realtime.onStatus(fn)                 'connecting' | 'online' | 'reconnecting' | 'offline'
//   useRealtimeEvent(type, handler), useRealtimeReady(handler), useRealtimeStatus()
//   notifyTyping(chatId), useTypingUsers(chatId)
//   usePresence(userId), useOnlineCount(ids)                 присутствие (presence.ts)
//
// Доставка синхронная, в порядке поступления от источника. Статус: без источника —
// `connecting`; `navigator.onLine === false` — `offline`; иначе — статус источника:
// `connecting` (первое подключение), `online`, `reconnecting` (связь потеряна).
// resetTyping() и resetPresence() — сброс «печатает…», присутствия и текущего
// пользователя при выходе.
//
// Источник подключается в одном месте — connectRealtimeSource(source): клиент WebSocket
// (`wsRealtimeSource` из `@/ws`) подключает `startSessionEffects()` в
// `app/session/sessionEffects.ts`, в обоих режимах. В `npm run dev:mock` кадры шлёт
// подставной WS-сервер `src/mocks/ws` (dev-панель и `window.__ws`). Экраны и сторы `@/ws`
// напрямую не импортируют.

export { connectRealtimeSource, realtime } from './realtime'
export type {
  EventHandler,
  FrameInfo,
  ReadyHandler,
  RealtimeSource,
  RealtimeStatus,
  ServerEventType,
  ServerPayload,
  SourceStatus,
  StatusHandler,
} from './realtime'
export { useRealtimeEvent, useRealtimeReady, useRealtimeStatus } from './hooks'
export {
  getTypingUsers,
  notifyTyping,
  resetTyping,
  TYPING_SEND_INTERVAL_MS,
  TYPING_TTL_MS,
  useTypingUsers,
} from './typing'
export { countOnline, getPresence, resetPresence, useOnlineCount, usePresence } from './presence'
export type { Presence } from './presence'
