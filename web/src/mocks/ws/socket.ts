// Подставное соединение WebSocket и подмена `globalThis.WebSocket`. Клиент `@/ws`
// создаёт сокет через globalThis.WebSocket и про моки ничего не знает: для `/ws` и
// `/ws/guest` на своём origin подмена отдаёт MockSocket, остальные адреса (Vite HMR и
// любые чужие) — настоящему WebSocket.
//
// Кадры обеих сторон доставляются асинхронно (по одному на задачу) через
// одну очередь сокета — как в настоящей сети, и порядок сохраняется.

const TRANSPORT_KEY = 'stream.mock.ws.transport'

/**
 * Следующая задача. MessageChannel, а не setTimeout: цепочки setTimeout браузер в фоновой
 * вкладке притормаживает до раза в секунду, а вкладки со звонком работают и в фоне.
 */
const taskQueue: (() => void)[] = []
let taskPort: MessagePort | null = null
function nextTask(fn: () => void): void {
  if (typeof MessageChannel === 'undefined') {
    setTimeout(fn, 0)
    return
  }
  if (!taskPort) {
    const channel = new MessageChannel()
    channel.port1.onmessage = () => taskQueue.shift()?.()
    taskPort = channel.port2
  }
  taskQueue.push(fn)
  taskPort.postMessage(null)
}

export type Transport = 'mock' | 'real'

/** Какой транспорт WebSocket выбран в подставном режиме (localStorage). */
export function transport(): Transport {
  try {
    return localStorage.getItem(TRANSPORT_KEY) === 'real' ? 'real' : 'mock'
  } catch {
    return 'mock'
  }
}

export function setTransport(value: Transport): void {
  try {
    localStorage.setItem(TRANSPORT_KEY, value)
  } catch {
    // localStorage недоступен — остаётся подставной транспорт.
  }
}

/** Сторона сервера: что делать с соединением и кадрами клиента. */
export interface MockServerSide {
  accept(socket: MockSocket, path: MockPath): void
  receive(socket: MockSocket, data: string): void
  closedByClient(socket: MockSocket): void
}

export type MockPath = '/ws' | '/ws/guest'

const CONNECTING = 0
const OPEN = 1
const CLOSING = 2
const CLOSED = 3

export class MockSocket extends EventTarget {
  static readonly CONNECTING = CONNECTING
  static readonly OPEN = OPEN
  static readonly CLOSING = CLOSING
  static readonly CLOSED = CLOSED
  readonly CONNECTING = CONNECTING
  readonly OPEN = OPEN
  readonly CLOSING = CLOSING
  readonly CLOSED = CLOSED

  readonly url: string
  readonly path: MockPath
  readyState = CONNECTING
  binaryType: BinaryType = 'blob'
  bufferedAmount = 0
  extensions = ''
  protocol = ''
  onopen: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null
  onerror: ((ev: Event) => void) | null = null

  private readonly server: MockServerSide
  private readonly queue: (() => void)[] = []
  private draining = false

  constructor(url: string, path: MockPath, server: MockServerSide) {
    super()
    this.url = url
    this.path = path
    this.server = server
    server.accept(this, path)
  }

  // ——— Сторона клиента (API WebSocket) ———

  send(data: string): void {
    if (this.readyState === CONNECTING) {
      throw new DOMException('WebSocket is still in CONNECTING state', 'InvalidStateError')
    }
    if (this.readyState !== OPEN) return
    this.enqueue(() => this.server.receive(this, data))
  }

  close(code = 1000, reason = ''): void {
    if (this.readyState === CLOSING || this.readyState === CLOSED) return
    this.readyState = CLOSING
    this.server.closedByClient(this)
    this.enqueue(() => this.finish(code, reason, true))
  }

  // ——— Сторона сервера ———

  serverOpen(): void {
    this.enqueue(() => {
      if (this.readyState !== CONNECTING) return
      this.readyState = OPEN
      this.fire(new Event('open'))
    })
  }

  serverSend(frame: unknown): void {
    const data = JSON.stringify(frame)
    this.enqueue(() => {
      if (this.readyState !== OPEN) return
      this.fire(new MessageEvent('message', { data }))
    })
  }

  /** Закрыть со стороны сервера; 1006 — «обрыв» (как потеря сети). */
  serverClose(code: number, reason = ''): void {
    this.enqueue(() => this.finish(code, reason, code !== 1006))
  }

  isOpen(): boolean {
    return this.readyState === OPEN
  }

  private finish(code: number, reason: string, wasClean: boolean): void {
    if (this.readyState === CLOSED) return
    this.readyState = CLOSED
    this.fire(new CloseEvent('close', { code, reason, wasClean }))
  }

  private fire(ev: Event): void {
    this.dispatchEvent(ev)
    const handler = this[`on${ev.type}` as 'onopen'] as ((e: Event) => void) | null
    handler?.call(this, ev)
  }

  private enqueue(fn: () => void): void {
    this.queue.push(fn)
    if (this.draining) return
    this.draining = true
    nextTask(() => this.drainOne())
  }

  /**
   * По одному кадру на задачу, как у настоящего WebSocket (каждое событие — своя задача):
   * между кадрами выполняются микрозадачи. Движок звонка на это опирается — `ack` на
   * `call.join` должен разрешить свой промис раньше, чем придёт следующий `call.state`.
   */
  private drainOne(): void {
    const job = this.queue.shift()
    job?.()
    if (this.queue.length > 0) nextTask(() => this.drainOne())
    else this.draining = false
  }
}

/** Подставной путь, если адрес ведёт на `/ws` или `/ws/guest` своего origin. */
function mockPath(url: string | URL): MockPath | null {
  let parsed: URL
  try {
    parsed = new URL(url, window.location.href)
  } catch {
    return null
  }
  if (parsed.host !== window.location.host) return null
  return parsed.pathname === '/ws' || parsed.pathname === '/ws/guest' ? parsed.pathname : null
}

/** Подменяет globalThis.WebSocket: `/ws` и `/ws/guest` — подставные, остальное — настоящее. */
export function patchWebSocket(server: MockServerSide): void {
  const Real = globalThis.WebSocket
  class PatchedWebSocket extends Real {
    constructor(url: string | URL, protocols?: string | string[]) {
      const path = transport() === 'mock' ? mockPath(url) : null
      if (path) {
        // Конструктор может вернуть другой объект — им и станет результат `new`.
        return new MockSocket(String(url), path, server) as unknown as PatchedWebSocket
      }
      super(url, protocols)
    }
  }
  globalThis.WebSocket = PatchedWebSocket
}
