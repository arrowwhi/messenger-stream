// Типы клиента WebSocket. Кадры и их полезная нагрузка — только из контракта
// (`@/api/generated/ws`, источник — api/ws/protocol.yaml); здесь лишь производные от них.

import type {
  AckPayload,
  ClientMessage,
  ReadyPayload,
  ServerMessage,
  WsErrorCode,
} from '@/api/generated/ws'

export type { AckPayload, ClientMessage, ReadyPayload, ServerMessage, WsErrorCode }

/** Тип кадра сервера. */
export type ServerType = ServerMessage['type']
/** Полезная нагрузка кадра сервера по его типу. */
export type PayloadOf<T extends ServerType> = Extract<ServerMessage, { type: T }>['payload']

/** Тип кадра клиента. */
export type ClientType = ClientMessage['type']
/** Полезная нагрузка кадра клиента по его типу. */
export type ClientPayloadOf<T extends ClientType> = Extract<ClientMessage, { type: T }>['payload']

/** Кадры звонков: сервер → клиент (`call.*`). */
export type CallServerType = Extract<ServerType, `call.${string}`>
/** Кадры звонков: клиент → сервер (`call.*`). */
export type CallClientMessage = Extract<ClientMessage, { type: `call.${string}` }>
export type CallClientType = CallClientMessage['type']

/** Почему соединение закрыто без повторов. */
export type ClosedReason =
  /** 4401 — нет или истекла сессия (у гостя — неверный или погасший токен). */
  | 'auth'
  /** 4409 — гостя вытеснило второе соединение с тем же токеном. */
  | 'replaced'

/**
 * Состояние соединения.
 *
 * - `idle` — не подключались или отключились сами (`disconnect`);
 * - `connecting` — первое подключение после `connect*`, ждём кадр `ready`;
 * - `open` — пришёл `ready`, можно слать команды;
 * - `reconnecting` — связь потеряна, `attempt` — номер повтора (с 1), `nextAt` — когда
 *   (мс, `Date.now()`) будет попытка; `null` — попытка идёт сейчас;
 * - `offline` — браузер без сети (`navigator.onLine === false`), повторы на паузе;
 * - `closed` — сервер закрыл соединение так, что повторять нельзя.
 */
export type WsStatus =
  | { kind: 'idle' }
  | { kind: 'connecting' }
  | { kind: 'open' }
  | { kind: 'reconnecting'; attempt: number; nextAt: number | null }
  | { kind: 'offline' }
  | { kind: 'closed'; reason: ClosedReason }

export interface ReadyInfo {
  /** false — первый `ready` после `connect*`; true — после восстановления связи. */
  recovered: boolean
}

export type ReadyHandler = (ready: ReadyPayload, info: ReadyInfo) => void

/** Код ошибки `request`: коды контракта и клиентские. */
export type WsRequestErrorCode =
  | WsErrorCode
  /** Нет соединения в момент отправки или оно оборвалось до ответа. */
  | 'disconnected'
  /** Сервер не ответил за `timeoutMs`. */
  | 'timeout'

/** Ошибка команды с `id`: `error {id, code, message}` от сервера или клиентская. */
export class WsRequestError extends Error {
  readonly code: WsRequestErrorCode

  constructor(code: WsRequestErrorCode, message: string) {
    super(message)
    this.name = 'WsRequestError'
    this.code = code
  }
}

export function isWsRequestError(e: unknown, code?: WsRequestErrorCode): e is WsRequestError {
  return e instanceof WsRequestError && (code === undefined || e.code === code)
}

export interface RequestOptions {
  /** Сколько ждать `ack`/`error`, мс; по умолчанию 10 000. */
  timeoutMs?: number
}
