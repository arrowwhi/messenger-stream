// Узкий интерфейс сигнального канала звонка. Движок не знает о WebSocket: ему дают
// объект с этими методами. Форма структурно совпадает с `callChannel` клиента WS (Ф2),
// поэтому он подставляется без адаптера; в разработке — подставная комната из `rtc/dev`.

import type {
  AckPayload,
  ClientCallJoin,
  ClientCallLeave,
  ClientCallMedia,
  ClientCallScreenStart,
  ClientCallScreenStop,
  ClientCallSignal,
  ReadyPayload,
  ServerMessage,
  ServerCallEnded,
  ServerCallPeerJoined,
  ServerCallPeerLeft,
  ServerCallPeerUpdated,
  ServerCallScreen,
  ServerCallSignal,
  ServerCallState,
  WsErrorCode,
} from '@/api/generated/ws'

/** Кадры, которые шлёт движок. */
export type CallClientFrame =
  | ClientCallJoin
  | ClientCallLeave
  | ClientCallSignal
  | ClientCallMedia
  | ClientCallScreenStart
  | ClientCallScreenStop

/** Эфемерные кадры (`send`, без ответа). Движок шлёт так только `call.media`. */
export type CallSendFrame = ClientCallSignal | ClientCallMedia

/**
 * Команды с ответом (`request`). `call.signal` тоже идёт командой с `id` (PROTOCOL §6):
 * отказ `rate_limited` движок повторяет (`signalQueue.ts`).
 */
export type CallRequestType =
  'call.join' | 'call.leave' | 'call.signal' | 'call.screen.start' | 'call.screen.stop'

export type CallClientPayload<T extends CallClientFrame['type']> = Extract<
  CallClientFrame,
  { type: T }
>['payload']

/** Кадры сервера, которые слушает движок. */
export type CallServerFrame =
  | ServerCallState
  | ServerCallPeerJoined
  | ServerCallPeerUpdated
  | ServerCallPeerLeft
  | ServerCallScreen
  | ServerCallSignal
  | ServerCallEnded

export type CallServerType = CallServerFrame['type']

/**
 * Полезная нагрузка кадра сервера по его типу. Считается по всему `ServerMessage` (а не по
 * `CallServerFrame`), чтобы обобщённый `on` клиента WS был совместим по типам.
 */
export type CallServerPayload<T extends ServerMessage['type']> = Extract<
  ServerMessage,
  { type: T }
>['payload']

/**
 * Обработчик с параметром, проверяемым бивариантно (приём из типов React): обобщённый
 * `on<T>(type: T, h: (p: PayloadOf<T>) => void)` иначе не сопоставить с узким интерфейсом.
 */
export type AnyPayloadHandler = { bivarianceHack(payload: unknown): void }['bivarianceHack']

export interface ReadyInfo {
  /** true — канал переподключился после обрыва (не первое подключение). */
  recovered: boolean
}

export interface SignalingChannel {
  /**
   * Подписка на кадр сервера; обработчик получает `payload`, порядок — как на проводе.
   * Возвращает отписку. Обработчик объявлен «бивариантно» (`AnyPayloadHandler`): так
   * структурно подходит обобщённый `on` клиента WS с любым набором типов. Внутри движка
   * подписка идёт через типизированный `listen()`.
   */
  on(type: CallServerType, handler: AnyPayloadHandler): () => void
  /** Эфемерный кадр без очереди (`call.media`): `false` — соединения нет, кадр не ушёл. */
  send(frame: CallSendFrame): boolean
  /**
   * Команда с `id` и ожиданием `ack`. Ошибка сервера — reject объектом с полями
   * `{ code, message }` (см. `signalingErrorCode`); обрыв или таймаут — reject без такого `code`.
   */
  request(type: 'call.join', payload: CallClientPayload<'call.join'>): Promise<AckPayload>
  request(type: 'call.leave', payload: CallClientPayload<'call.leave'>): Promise<AckPayload>
  /**
   * Сигнал WebRTC. Потерянные при обрыве описания и кандидаты движок восполняет сам: после
   * возврата канала он входит заново и шлёт новый offer по каждому соединению.
   */
  request(type: 'call.signal', payload: CallClientPayload<'call.signal'>): Promise<AckPayload>
  request(
    type: 'call.screen.start',
    payload: CallClientPayload<'call.screen.start'>,
  ): Promise<AckPayload>
  request(
    type: 'call.screen.stop',
    payload: CallClientPayload<'call.screen.stop'>,
  ): Promise<AckPayload>
  /**
   * Каждый `ready`. При `recovered: true` соединение уже открыто: движок сразу повторяет
   * `call.join`, если его звонок есть в `ready.calls`. Возвращает отписку.
   */
  onReady(handler: (ready: ReadyPayload, info: ReadyInfo) => void): () => void
  /** Необязательно: текущее состояние соединения (`'open'` или объект с таким полем). */
  status?(): unknown
  /**
   * Необязательно: смена состояния соединения. Без неё движок узнаёт об обрыве только по
   * следующему `ready` и фазу `reconnecting` до него не показывает.
   */
  subscribeStatus?(handler: (status: unknown) => void): () => void
}

/**
 * Открыто ли соединение по значению `status()`: строка `'open'` или объект, у которого
 * `kind` / `state` / `type` / `status` равно `'open'` (форма статуса Ф2 не фиксируется).
 */
export function isOpenStatus(s: unknown): boolean {
  if (s === 'open') return true
  if (typeof s !== 'object' || s === null) return false
  const o = s as Record<string, unknown>
  return o.kind === 'open' || o.state === 'open' || o.type === 'open' || o.status === 'open'
}

/** Типизированная подписка поверх `SignalingChannel.on`. */
export function listen<T extends CallServerType>(
  ch: SignalingChannel,
  type: T,
  handler: (payload: CallServerPayload<T>) => void,
): () => void {
  return ch.on(type, handler as AnyPayloadHandler)
}

/** Ошибка команды с кодом протокола; так её отклоняют подставные каналы. */
export class SignalingError extends Error {
  readonly code: WsErrorCode

  constructor(code: WsErrorCode, message: string = code) {
    super(message)
    this.name = 'SignalingError'
    this.code = code
  }
}

const WS_ERROR_CODES: ReadonlySet<string> = new Set<WsErrorCode>([
  'bad_request',
  'unauthorized',
  'forbidden',
  'not_found',
  'room_full',
  'not_in_call',
  'screen_busy',
  'busy',
  'call_ended',
  'rate_limited',
  'internal',
])

/**
 * Код протокола из ошибки `request`, либо null (обрыв, таймаут). Утиная типизация:
 * подходит любой объект с полем `code` из `WsErrorCode`, не только `SignalingError`.
 */
export function signalingErrorCode(e: unknown): WsErrorCode | null {
  if (typeof e !== 'object' || e === null || !('code' in e)) return null
  const code = (e as { code: unknown }).code
  return typeof code === 'string' && WS_ERROR_CODES.has(code) ? (code as WsErrorCode) : null
}
