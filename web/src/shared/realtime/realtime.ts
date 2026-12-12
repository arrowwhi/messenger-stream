// Ядро слоя живых событий: один подключённый источник кадров, раздача подписчикам по типу,
// статус связи. Описание слоя и точки подключения — в index.ts.

import type { ClientMessage, ReadyPayload, ServerMessage } from '@/api/generated/ws'

/**
 * Статус источника: `connecting` — первое подключение ещё не завершилось, `online` —
 * соединение есть, `reconnecting` — связь была и пропала (идёт повтор или его не будет).
 */
export type SourceStatus = 'connecting' | 'online' | 'reconnecting'

/**
 * Статус связи для экранов: `connecting` — источник не подключён или ещё ни разу не
 * соединился (баннер «нет связи» не нужен), `reconnecting` — связь потеряна, `offline` —
 * браузер сообщает, что сети нет.
 */
export type RealtimeStatus = 'connecting' | 'online' | 'reconnecting' | 'offline'

/** Сведения о кадре: `recovered` — первый кадр после восстановления оборванного соединения. */
export interface FrameInfo {
  recovered: boolean
}

/**
 * Источник кадров сервера. Его реализует клиент WebSocket (`wsRealtimeSource` из `@/ws`).
 * Кадры отдаются синхронно, в порядке поступления.
 */
export interface RealtimeSource {
  subscribe(fn: (frame: ServerMessage, info: FrameInfo) => void): () => void
  /** Отправить кадр; false — соединения нет, кадр не отправлен. */
  send(frame: ClientMessage): boolean
  status(): SourceStatus
  onStatus(fn: (status: SourceStatus) => void): () => void
}

/** Тип кадра сервера: `message.new`, `chat.read`… */
export type ServerEventType = ServerMessage['type']

/** Полезная нагрузка кадра данного типа. */
export type ServerPayload<T extends ServerEventType> = Extract<
  ServerMessage,
  { type: T }
>['payload']

export type EventHandler<T extends ServerEventType> = (
  payload: ServerPayload<T>,
  info: FrameInfo,
) => void
export type ReadyHandler = (ready: ReadyPayload, info: FrameInfo) => void
export type StatusHandler = (status: RealtimeStatus) => void

type AnyHandler = (payload: never, info: FrameInfo) => void

const handlers = new Map<ServerEventType, Set<AnyHandler>>()
const readyHandlers = new Set<ReadyHandler>()
const statusHandlers = new Set<StatusHandler>()
/** Внутренние наблюдатели всех кадров (печатает…); вызываются раньше подписчиков. */
const frameTaps = new Set<(frame: ServerMessage, info: FrameInfo) => void>()
const detachHooks = new Set<() => void>()
/** Внутренние наблюдатели статуса самого источника (сокета), без поправки на navigator.onLine. */
const sourceStatusTaps = new Set<(status: SourceStatus) => void>()

let source: RealtimeSource | null = null
let detachSource: (() => void) | null = null
let lastStatus: RealtimeStatus = computeStatus()

function computeStatus(): RealtimeStatus {
  if (!source) return 'connecting'
  if (typeof navigator !== 'undefined' && navigator.onLine === false) return 'offline'
  return source.status()
}

function refreshStatus(): void {
  const next = computeStatus()
  if (next === lastStatus) return
  lastStatus = next
  for (const fn of [...statusHandlers]) {
    try {
      fn(next)
    } catch (err) {
      console.error('[realtime] status handler failed', err)
    }
  }
}

if (typeof window !== 'undefined') {
  window.addEventListener('online', refreshStatus)
  window.addEventListener('offline', refreshStatus)
}

function dispatch(frame: ServerMessage, info: FrameInfo): void {
  for (const tap of [...frameTaps]) tap(frame, info)
  if (frame.type === 'ready') {
    for (const fn of [...readyHandlers]) {
      try {
        fn(frame.payload, info)
      } catch (err) {
        console.error('[realtime] ready handler failed', err)
      }
    }
  }
  const set = handlers.get(frame.type)
  if (!set) return
  for (const fn of [...set]) {
    try {
      ;(fn as (payload: unknown, info: FrameInfo) => void)(frame.payload, info)
    } catch (err) {
      console.error(`[realtime] ${frame.type} handler failed`, err)
    }
  }
}

/**
 * Подключить источник кадров — единственная точка подключения. Прежний источник, если
 * был, отключается. Возвращает отключение (после него статус снова `connecting`).
 */
export function connectRealtimeSource(next: RealtimeSource): () => void {
  detachSource?.()
  source = next
  const unsubscribeFrames = next.subscribe(dispatch)
  const unsubscribeStatus = next.onStatus((status) => {
    for (const tap of [...sourceStatusTaps]) tap(status)
    refreshStatus()
  })
  let detached = false
  const detach = () => {
    if (detached) return
    detached = true
    unsubscribeFrames()
    unsubscribeStatus()
    if (source === next) {
      source = null
      detachSource = null
    }
    for (const fn of [...detachHooks]) fn()
    refreshStatus()
  }
  detachSource = detach
  refreshStatus()
  return detach
}

/** Внутреннее: подписка на все кадры и на отключение источника (для «печатает…»). */
export function tapFrames(
  tap: (frame: ServerMessage, info: FrameInfo) => void,
  onDetach: () => void,
): void {
  frameTaps.add(tap)
  detachHooks.add(onDetach)
}

/**
 * Внутреннее: статус соединения источника (`online` — сокет открыт и прошёл `ready`).
 * В отличие от `realtime.onStatus`, не уходит в `offline` по событию браузера: открытое
 * соединение может пережить короткую потерю сети.
 */
export function tapSourceStatus(tap: (status: SourceStatus) => void): void {
  sourceStatusTaps.add(tap)
}

export const realtime = {
  /** Подписка на кадры сервера одного типа; возвращает отписку. */
  on<T extends ServerEventType>(type: T, handler: EventHandler<T>): () => void {
    let set = handlers.get(type)
    if (!set) {
      set = new Set()
      handlers.set(type, set)
    }
    const stored = handler as AnyHandler
    set.add(stored)
    return () => {
      set.delete(stored)
    }
  },

  /**
   * Кадр `ready`: после входа (`recovered: false`) и после восстановления связи
   * (`recovered: true` — пропущенное нужно перечитать по REST).
   */
  onReady(handler: ReadyHandler): () => void {
    readyHandlers.add(handler)
    return () => {
      readyHandlers.delete(handler)
    }
  },

  /** Отправить кадр клиента; без источника или без соединения — false. */
  send(frame: ClientMessage): boolean {
    return source ? source.send(frame) : false
  },

  status(): RealtimeStatus {
    return lastStatus
  },

  /** Подписка на смену статуса; возвращает отписку. */
  onStatus(handler: StatusHandler): () => void {
    statusHandlers.add(handler)
    return () => {
      statusHandlers.delete(handler)
    }
  },
}
