// Слой живых событий — единственный фасад, через который экраны получают кадры сервера
// (api/PROTOCOL.md, типы — @/api/generated/ws) и отправляют эфемерные кадры клиента.
//
//   realtime.on('message.new', ({ message }) => …)          → отписка
//   realtime.onReady((ready, { recovered }) => …)            → отписка; recovered — после обрыва
//   realtime.send(frame)                                      → false без соединения
//   realtime.status() / realtime.onStatus(fn)                 'connecting' | 'online' | 'reconnecting' | 'offline'
//   useRealtimeEvent(type, handler), useRealtimeReady(handler), useRealtimeStatus()
//   notifyTyping(chatId), useTypingUsers(chatId)
//
// Доставка синхронная, в порядке поступления от источника. Статус: без источника —
// `connecting`; `navigator.onLine === false` — `offline`; иначе — статус источника.
//
// Источник подключается в одном месте — connectRealtimeSource(source):
// - сейчас в `npm run dev:mock` его подключает подставной `mocks/live/setup.ts` (переводит
//   факты шины mocks/bus.ts в кадры глазами текущего пользователя);
// - клиент WebSocket (Ф2) вызовет `connectRealtimeSource(wsRealtimeSource)` из
//   `app/session/sessionEffects.ts` при входе и отключит при выходе. Подставной
//   `mocks/live` удаляет тот, кто сливается вторым. Экраны при этом не меняются.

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
  TYPING_SEND_INTERVAL_MS,
  TYPING_TTL_MS,
  useTypingUsers,
} from './typing'
