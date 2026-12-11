// Клиент WebSocket: публичный API. Памятка — ./README.md, протокол — api/PROTOCOL.md.
//
// Экраны чатов `@/ws` напрямую не импортируют — они ходят через `shared/realtime`, для
// которого здесь есть источник `wsRealtimeSource`. Движок звонков — через `callChannel`.

import { client } from './instance'
import type {
  AckPayload,
  ClientMessage,
  ClientPayloadOf,
  ClientType,
  PayloadOf,
  ReadyHandler,
  RequestOptions,
  ServerType,
  WsStatus,
} from './types'

export const ws = {
  /** Подключиться как пользователь: `GET /ws` с cookie сессии. Повтор — без эффекта. */
  connectUser(): void {
    client.connectUser()
  },
  /** Подключиться как гость: `GET /ws/guest`, первым кадром `guest.auth {guest_token}`. */
  connectGuest(token: string): void {
    client.connectGuest(token)
  },
  /** Закрыть соединение кодом 1000: статус `idle`, без повторов. */
  disconnect(): void {
    client.disconnect()
  },
  /** Кадры сервера одного типа, синхронно и в порядке провода. Возвращает отписку. */
  on<T extends ServerType>(type: T, handler: (payload: PayloadOf<T>) => void): () => void {
    return client.on(type, handler)
  },
  /** Каждый `ready`. В момент вызова статус уже `open`. */
  onReady(handler: ReadyHandler): () => void {
    return client.onReady(handler)
  },
  /** Сервер закрыл соединение пользователя кодом 4401 — сессия потеряна (у гостя — нет). */
  onAuthLost(handler: () => void): () => void {
    return client.onAuthLost(handler)
  },
  /** Эфемерный кадр; без соединения в статусе `open` — false, очереди нет. */
  send(frame: ClientMessage): boolean {
    return client.send(frame)
  },
  /** Команда с `id`: ack → resolve, error/обрыв/тайм-аут → reject `WsRequestError`. */
  request<T extends ClientType>(
    type: T,
    payload: ClientPayloadOf<T>,
    opts?: RequestOptions,
  ): Promise<AckPayload> {
    return client.request(type, payload, opts)
  },
  status(): WsStatus {
    return client.status()
  },
  subscribeStatus(handler: (status: WsStatus) => void): () => void {
    return client.subscribeStatus(handler)
  },
}

export { callChannel, type CallChannel } from './callChannel'
export { useWsEvent, useWsReady, useWsStatus } from './hooks'
export { toRealtimeStatus, wsRealtimeSource, type RealtimeSourceStatus } from './realtimeSource'
export {
  WsRequestError,
  isWsRequestError,
  type AckPayload,
  type CallClientMessage,
  type CallClientType,
  type CallServerType,
  type ClientPayloadOf,
  type ClientType,
  type ClosedReason,
  type PayloadOf,
  type ReadyHandler,
  type ReadyInfo,
  type RequestOptions,
  type ServerType,
  type WsRequestErrorCode,
  type WsStatus,
} from './types'
