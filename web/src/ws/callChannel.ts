// Узкий канал звонков для движка WebRTC (`web/src/rtc`): только кадры `call.*`. Ограничение
// — на уровне типов. Движок `@/ws` не импортирует: у него свой структурный интерфейс
// (`rtc/signaling.ts`), которому этот объект соответствует без адаптера.

import { client } from './instance'
import type {
  AckPayload,
  CallClientMessage,
  CallClientType,
  CallServerType,
  ClientPayloadOf,
  PayloadOf,
  ReadyHandler,
  WsStatus,
} from './types'

export const callChannel = {
  /** Кадры сервера `call.*`, синхронно и в порядке провода. Возвращает отписку. */
  on<T extends CallServerType>(type: T, handler: (payload: PayloadOf<T>) => void): () => void {
    return client.on(type, handler)
  },
  /** Каждый `ready`; при `recovered: true` соединение уже `open` — можно сразу `call.join`. */
  onReady(handler: ReadyHandler): () => void {
    return client.onReady(handler)
  },
  /** Эфемерный кадр (`call.media`; движок шлёт `call.signal` через `request`); нет соединения — false. */
  send(frame: CallClientMessage): boolean {
    return client.send(frame)
  },
  /** Команда `call.*` с ожиданием `ack`; reject — `WsRequestError {code, message}`. */
  request<T extends CallClientType>(type: T, payload: ClientPayloadOf<T>): Promise<AckPayload> {
    return client.request(type, payload)
  },
  status(): WsStatus {
    return client.status()
  },
  subscribeStatus(handler: (status: WsStatus) => void): () => void {
    return client.subscribeStatus(handler)
  },
}

export type CallChannel = typeof callChannel
