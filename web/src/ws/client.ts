// Клиент WebSocket: одно соединение на вкладку, автомат состояний, пульс,
// переподключение с экспоненциальной задержкой, раздача кадров подписчикам и команды
// с подтверждением (`request` → `ack`/`error`). Протокол — api/PROTOCOL.md.
//
// Класс не знает про сессию, роутер и подставной сервер: соединение открывают и
// закрывают снаружи (app/session/sessionEffects.ts, экран гостя). Зависимости от
// браузера (сокет, сеть, видимость вкладки) передаются в конструктор — так автомат
// проверяется юнит-тестами без сети (client.test.ts). Таймеры и время — глобальные
// setTimeout/setInterval и Date.now (в тестах их подменяют фальшивые таймеры vitest).

import { createStore, type StoreApi } from 'zustand/vanilla'
import { parseServerFrame } from './frames'
import { closeAction, reconnectDelay } from './policy'
import {
  WsRequestError,
  type AckPayload,
  type ClientMessage,
  type ClientPayloadOf,
  type ClientType,
  type ClosedReason,
  type PayloadOf,
  type ReadyHandler,
  type ReadyInfo,
  type RequestOptions,
  type ServerMessage,
  type ServerType,
  type WsStatus,
} from './types'

/** Как часто слать `ping`, мс (сервер закрывает молчащее 60 с соединение). */
export const PING_INTERVAL_MS = 25_000
/** Сколько ждать любого кадра после `ping`, прежде чем считать соединение мёртвым, мс. */
export const PONG_TIMEOUT_MS = 10_000
/** Сколько ждать `ready` после начала подключения, мс. */
export const CONNECT_TIMEOUT_MS = 15_000
/** Тайм-аут `request` по умолчанию, мс. */
export const REQUEST_TIMEOUT_MS = 10_000
/** Шаг служебного таймера: пульс и детектор сна, мс. */
export const TICK_MS = 5_000
/** Разрыв между тиками больше этого — компьютер спал (или вкладку морозили), мс. */
export const SLEEP_GAP_MS = 2 * TICK_MS

/** Пути WebSocket на том же origin, что и страница. */
export type WsPath = '/ws' | '/ws/guest'

/** Минимум от WebSocket, который нужен клиенту (подменяется в тестах). */
export interface SocketLike {
  readonly readyState: number
  send(data: string): void
  close(code?: number, reason?: string): void
  addEventListener(type: 'open' | 'message' | 'close' | 'error', fn: (ev: Event) => void): void
}

/** Сеть и видимость вкладки. */
export interface WsEnvironment {
  /** false — браузер точно без сети (`navigator.onLine === false`). */
  isOnline(): boolean
  /** Подписка на события окружения; возвращает отписку. */
  watch(handlers: { online(): void; offline(): void; visible(): void }): () => void
}

export interface WsDeps {
  createSocket(path: WsPath): SocketLike
  env: WsEnvironment
  /** [0, 1) — для джиттера задержки повтора. */
  random(): number
  /** Предупреждение о непонятном кадре сервера: в dev — console.warn, в проде — молча. */
  warn(message: string, detail?: unknown): void
}

const SOCKET_OPEN = 1
const SOCKET_CONNECTING = 0

type Mode = { kind: 'user' } | { kind: 'guest'; token: string }

interface Pending {
  resolve(ack: AckPayload): void
  reject(err: WsRequestError): void
  timer: ReturnType<typeof setTimeout>
}

type AnyHandler = (payload: never) => void
export type FrameHandler = (frame: ServerMessage, info: ReadyInfo) => void

const NOT_RECOVERED: ReadyInfo = { recovered: false }

const TEXT = {
  disconnected: 'Нет соединения с сервером',
  timeout: 'Сервер не ответил вовремя',
}

function sameStatus(a: WsStatus, b: WsStatus): boolean {
  if (a.kind !== b.kind) return false
  if (a.kind === 'reconnecting' && b.kind === 'reconnecting') {
    return a.attempt === b.attempt && a.nextAt === b.nextAt
  }
  if (a.kind === 'closed' && b.kind === 'closed') return a.reason === b.reason
  return true
}

function addTo<T>(set: Set<T>, item: T): () => void {
  set.add(item)
  return () => {
    set.delete(item)
  }
}

/** Вызывает каждого подписчика; исключение одного пишется в консоль и не мешает остальным. */
function callEach<A extends unknown[]>(fns: Iterable<(...args: A) => void>, ...args: A): void {
  for (const fn of [...fns]) {
    try {
      fn(...args)
    } catch (err) {
      console.error('[ws] subscriber failed', err)
    }
  }
}

export class WsClient {
  /** Состояние соединения (zustand без React; хук — useWsStatus). */
  readonly store: StoreApi<{ status: WsStatus }>

  private readonly deps: WsDeps
  private mode: Mode | null = null
  private socket: SocketLike | null = null
  /** Номер повтора подряд; 0 — первое подключение или после `ready`. */
  private attempt = 0
  /** Был ли `ready` с момента connect* — следующий `ready` будет recovered. */
  private hadReady = false
  /** Раньше этого момента повтор не делается даже по внеочередной проверке (4429). */
  private retryNotBefore = 0
  private retryTimer: ReturnType<typeof setTimeout> | null = null
  private connectTimer: ReturnType<typeof setTimeout> | null = null
  private deadTimer: ReturnType<typeof setTimeout> | null = null
  private tickTimer: ReturnType<typeof setInterval> | null = null
  private lastTick = 0
  private lastPingAt = 0
  private seq = 0
  private readonly pending = new Map<string, Pending>()
  private readonly typeListeners = new Map<ServerType, Set<AnyHandler>>()
  private readonly frameListeners = new Set<FrameHandler>()
  private readonly readyListeners = new Set<ReadyHandler>()
  private readonly authLostListeners = new Set<() => void>()
  private unwatchEnv: (() => void) | null = null

  constructor(deps: WsDeps) {
    this.deps = deps
    this.store = createStore<{ status: WsStatus }>()(() => ({ status: { kind: 'idle' } }))
  }

  // ——— Соединение ———

  /** Подключиться как пользователь (`/ws`, cookie сессии). Повторный вызов — без эффекта. */
  connectUser(): void {
    this.connect({ kind: 'user' })
  }

  /** Подключиться как гость (`/ws/guest`, первым кадром `guest.auth`). */
  connectGuest(token: string): void {
    this.connect({ kind: 'guest', token })
  }

  /** Закрыть соединение (1000) без повторов; статус `idle`, ожидающие `request` отклоняются. */
  disconnect(): void {
    this.teardown(1000)
    this.mode = null
    this.setStatus({ kind: 'idle' })
  }

  status(): WsStatus {
    return this.store.getState().status
  }

  /** Подписка на смену статуса; возвращает отписку. */
  subscribeStatus(fn: (status: WsStatus) => void): () => void {
    return this.store.subscribe((s, prev) => {
      if (s.status !== prev.status) fn(s.status)
    })
  }

  // ——— Подписки ———

  /** Кадры сервера одного типа. Доставка синхронная, в порядке провода. */
  on<T extends ServerType>(type: T, handler: (payload: PayloadOf<T>) => void): () => void {
    let set = this.typeListeners.get(type)
    if (!set) {
      set = new Set()
      this.typeListeners.set(type, set)
    }
    return addTo(set, handler as AnyHandler)
  }

  /** Каждый `ready`: `recovered: false` — первый после connect*, true — после восстановления. */
  onReady(handler: ReadyHandler): () => void {
    return addTo(this.readyListeners, handler)
  }

  /** Сервер закрыл соединение пользователя кодом 4401 (сессия потеряна); у гостя не вызывается. */
  onAuthLost(handler: () => void): () => void {
    return addTo(this.authLostListeners, handler)
  }

  /**
   * Все кадры-события подряд (включая `ready` и `error` без `id`; без `ack` и `pong`),
   * в порядке провода. `info.recovered` значим только для `ready`.
   */
  onFrame(handler: FrameHandler): () => void {
    return addTo(this.frameListeners, handler)
  }

  // ——— Отправка ———

  /** Эфемерный кадр. Нет соединения в статусе `open` — false; очереди нет. */
  send(frame: ClientMessage): boolean {
    const socket = this.openSocket()
    if (!socket) return false
    try {
      socket.send(JSON.stringify(frame))
      return true
    } catch {
      return false
    }
  }

  /**
   * Команда с `id`: ждёт `ack` или `error` с тем же `id`. Отклоняется `WsRequestError`:
   * код сервера, `disconnected` (нет связи или обрыв до ответа), `timeout`.
   */
  request<T extends ClientType>(
    type: T,
    payload: ClientPayloadOf<T>,
    opts: RequestOptions = {},
  ): Promise<AckPayload> {
    const socket = this.openSocket()
    if (!socket) return Promise.reject(new WsRequestError('disconnected', TEXT.disconnected))
    const id = `c-${++this.seq}`
    return new Promise<AckPayload>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id)
        reject(new WsRequestError('timeout', TEXT.timeout))
      }, opts.timeoutMs ?? REQUEST_TIMEOUT_MS)
      this.pending.set(id, { resolve, reject, timer })
      try {
        socket.send(JSON.stringify({ type, id, payload }))
      } catch {
        clearTimeout(timer)
        this.pending.delete(id)
        reject(new WsRequestError('disconnected', TEXT.disconnected))
      }
    })
  }

  // ——— Автомат ———

  private connect(mode: Mode): void {
    const kind = this.status().kind
    const same =
      this.mode !== null &&
      this.mode.kind === mode.kind &&
      (mode.kind !== 'guest' || (this.mode.kind === 'guest' && this.mode.token === mode.token))
    if (same && kind !== 'idle' && kind !== 'closed') return
    this.teardown(1000)
    this.mode = mode
    this.attempt = 0
    this.hadReady = false
    this.retryNotBefore = 0
    this.unwatchEnv = this.deps.env.watch({
      online: () => this.onOnline(),
      offline: () => this.onOffline(),
      visible: () => this.checkNow(),
    })
    this.lastTick = Date.now()
    this.tickTimer = setInterval(() => this.tick(), TICK_MS)
    this.dial()
  }

  /** Новое соединение (первое или повтор). */
  private dial(): void {
    this.clearTimer('retryTimer')
    const mode = this.mode
    if (!mode) return
    if (!this.deps.env.isOnline()) {
      this.setStatus({ kind: 'offline' })
      return
    }
    this.setStatus(
      this.attempt === 0
        ? { kind: 'connecting' }
        : { kind: 'reconnecting', attempt: this.attempt, nextAt: null },
    )
    let socket: SocketLike
    try {
      socket = this.deps.createSocket(mode.kind === 'guest' ? '/ws/guest' : '/ws')
    } catch (err) {
      this.deps.warn('[ws] cannot create socket', err)
      this.scheduleRetry(0)
      return
    }
    this.socket = socket
    this.connectTimer = setTimeout(() => this.onDead(), CONNECT_TIMEOUT_MS)

    socket.addEventListener('open', () => {
      if (socket !== this.socket) return
      this.lastPingAt = Date.now()
      if (mode.kind === 'guest') {
        const auth: ClientMessage = { type: 'guest.auth', payload: { guest_token: mode.token } }
        socket.send(JSON.stringify(auth))
      }
    })
    socket.addEventListener('message', (ev) => {
      if (socket !== this.socket) return
      this.onData((ev as MessageEvent).data)
    })
    socket.addEventListener('close', (ev) => {
      if (socket !== this.socket) return
      this.onSocketClosed((ev as CloseEvent).code)
    })
  }

  private scheduleRetry(minDelayMs: number): void {
    this.attempt++
    const now = Date.now()
    this.retryNotBefore = now + minDelayMs
    if (!this.deps.env.isOnline()) {
      this.setStatus({ kind: 'offline' })
      return
    }
    const delay = Math.max(minDelayMs, reconnectDelay(this.attempt, this.deps.random()))
    this.setStatus({ kind: 'reconnecting', attempt: this.attempt, nextAt: now + delay })
    this.clearTimer('retryTimer')
    this.retryTimer = setTimeout(() => this.dial(), delay)
  }

  private onSocketClosed(code: number): void {
    this.dropSocket()
    const action = closeAction(code)
    if (action.kind === 'stop') {
      this.stop(action.reason)
      return
    }
    this.scheduleRetry(action.minDelayMs)
  }

  /** Соединение молчит после ping или не дождалось ready: закрыть и переподключиться. */
  private onDead(): void {
    if (!this.socket) return
    this.dropSocket(4000, 'heartbeat timeout')
    this.scheduleRetry(0)
  }

  private stop(reason: ClosedReason): void {
    const wasUser = this.mode?.kind === 'user'
    this.teardown()
    this.mode = null
    this.setStatus({ kind: 'closed', reason })
    // Только сессия пользователя: 4401 гостя (неверный или погасший токен) сессию
    // пользователя в этой вкладке не трогает — экран гостя смотрит на статус closed.
    if (reason === 'auth' && wasUser) callEach(this.authLostListeners)
  }

  /** Снять таймеры, подписки окружения и сокет (с закрытием кодом `code`). */
  private teardown(code?: number): void {
    this.clearTimer('retryTimer')
    if (this.tickTimer !== null) clearInterval(this.tickTimer)
    this.tickTimer = null
    this.unwatchEnv?.()
    this.unwatchEnv = null
    this.dropSocket(code)
  }

  /** Забыть текущий сокет; ожидающие `request` отклоняются как `disconnected`. */
  private dropSocket(code?: number, reason?: string): void {
    const socket = this.socket
    this.socket = null
    this.clearTimer('connectTimer')
    this.clearTimer('deadTimer')
    if (
      socket &&
      code !== undefined &&
      (socket.readyState === SOCKET_OPEN || socket.readyState === SOCKET_CONNECTING)
    ) {
      try {
        socket.close(code, reason)
      } catch {
        // Уже закрыт — неважно.
      }
    }
    const pending = [...this.pending.values()]
    this.pending.clear()
    for (const p of pending) {
      clearTimeout(p.timer)
      p.reject(new WsRequestError('disconnected', TEXT.disconnected))
    }
  }

  // ——— Кадры ———

  private onData(data: unknown): void {
    // Любой кадр — признак живого соединения.
    this.clearTimer('deadTimer')
    const parsed = parseServerFrame(data)
    if (!parsed.ok) {
      this.deps.warn(`[ws] ignored server frame: ${parsed.reason}`, parsed.type)
      return
    }
    const { frame, route } = parsed
    switch (route) {
      case 'ready':
        if (frame.type === 'ready') this.onReadyFrame(frame.payload)
        return
      case 'event':
        this.emit(frame, NOT_RECOVERED)
        return
      case 'ack':
        if (frame.type === 'ack') this.settle(frame.payload.id, (p) => p.resolve(frame.payload))
        this.emitTyped(frame)
        return
      case 'error': {
        if (frame.type !== 'error') return
        const { id, code, message } = frame.payload
        if (id === undefined) {
          this.emit(frame, NOT_RECOVERED)
          return
        }
        // Ответ на команду с id: только ожидающему request. Опоздавший (после тайм-аута)
        // или на кадр с id, отправленный через send, подписчикам не рассылается.
        if (!this.settle(id, (p) => p.reject(new WsRequestError(code, message)))) {
          this.deps.warn('[ws] error frame for unknown request id', code)
        }
        return
      }
      case 'pong':
        return
      default: {
        const unreachable: never = route
        void unreachable
      }
    }
  }

  private onReadyFrame(payload: PayloadOf<'ready'>): void {
    this.clearTimer('connectTimer')
    const info: ReadyInfo = { recovered: this.hadReady }
    this.hadReady = true
    this.attempt = 0
    this.retryNotBefore = 0
    this.lastPingAt = Date.now()
    this.setStatus({ kind: 'open' })
    callEach(this.readyListeners, payload, info)
    this.emit({ type: 'ready', payload }, info)
  }

  private settle(id: string, fn: (p: Pending) => void): boolean {
    const p = this.pending.get(id)
    if (!p) return false
    this.pending.delete(id)
    clearTimeout(p.timer)
    fn(p)
    return true
  }

  private emitTyped(frame: ServerMessage): void {
    const set = this.typeListeners.get(frame.type)
    if (set) callEach(set as Set<(p: unknown) => void>, frame.payload)
  }

  private emit(frame: ServerMessage, info: ReadyInfo): void {
    this.emitTyped(frame)
    callEach(this.frameListeners, frame, info)
  }

  // ——— Пульс и внеочередные проверки ———

  private tick(): void {
    const now = Date.now()
    const gap = now - this.lastTick
    this.lastTick = now
    if (gap > SLEEP_GAP_MS) {
      this.checkNow()
      return
    }
    if (this.status().kind === 'open' && now - this.lastPingAt >= PING_INTERVAL_MS - TICK_MS / 2) {
      this.ping()
    }
  }

  private ping(): void {
    const socket = this.openSocket()
    if (!socket) return
    this.lastPingAt = Date.now()
    try {
      socket.send(JSON.stringify({ type: 'ping', payload: {} } satisfies ClientMessage))
    } catch {
      // Сломанный сокет обнаружит таймер ниже.
    }
    if (this.deadTimer === null) {
      this.deadTimer = setTimeout(() => this.onDead(), PONG_TIMEOUT_MS)
    }
  }

  /**
   * Внеочередная проверка (вкладка стала видимой, появилась сеть, проснулись после сна):
   * открытое соединение — немедленный ping, ожидание повтора — попытка сразу.
   */
  private checkNow(): void {
    const status = this.status()
    switch (status.kind) {
      case 'open':
        if (this.deadTimer === null) this.ping()
        return
      case 'reconnecting':
        if (status.nextAt !== null && Date.now() >= this.retryNotBefore) this.dial()
        return
      case 'offline':
        if (this.deps.env.isOnline() && Date.now() >= this.retryNotBefore) this.dial()
        return
      default:
        return
    }
  }

  private onOnline(): void {
    if (this.status().kind === 'offline') {
      if (Date.now() >= this.retryNotBefore) this.dial()
      else this.scheduleRetryAt(this.retryNotBefore)
      return
    }
    this.checkNow()
  }

  private onOffline(): void {
    const status = this.status()
    if (status.kind === 'reconnecting' && status.nextAt !== null) {
      // Ждали повтора — ставим на паузу до события online.
      this.clearTimer('retryTimer')
      this.setStatus({ kind: 'offline' })
      return
    }
    // Открытое соединение может пережить короткую потерю сети: проверяем его пингом.
    this.checkNow()
  }

  private scheduleRetryAt(at: number): void {
    this.clearTimer('retryTimer')
    this.setStatus({ kind: 'reconnecting', attempt: Math.max(1, this.attempt), nextAt: at })
    this.retryTimer = setTimeout(() => this.dial(), Math.max(0, at - Date.now()))
  }

  // ——— Мелочи ———

  /** Сокет, по которому можно слать: статус `open` и readyState OPEN. */
  private openSocket(): SocketLike | null {
    const socket = this.socket
    if (!socket || this.status().kind !== 'open' || socket.readyState !== SOCKET_OPEN) return null
    return socket
  }

  private clearTimer(name: 'retryTimer' | 'connectTimer' | 'deadTimer'): void {
    const t = this[name]
    if (t !== null) clearTimeout(t)
    this[name] = null
  }

  private setStatus(status: WsStatus): void {
    if (sameStatus(this.status(), status)) return
    this.store.setState({ status })
  }
}
