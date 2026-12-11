import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  CONNECT_TIMEOUT_MS,
  PING_INTERVAL_MS,
  PONG_TIMEOUT_MS,
  TICK_MS,
  WsClient,
  type SocketLike,
  type WsPath,
} from './client'
import { RATE_LIMITED_MIN_DELAY_MS, RECONNECT_CAP_MS } from './policy'
import { WsRequestError } from './types'

type Listener = (ev: Event) => void

/** Сокет без сети: тест сам «открывает» его, присылает кадры и закрывает. */
class FakeSocket implements SocketLike {
  readyState = 0
  readonly sent: { type: string; id?: string; payload: unknown }[] = []
  closedWith: { code?: number; reason?: string } | null = null
  private readonly listeners = new Map<string, Listener[]>()

  constructor(readonly path: WsPath) {}

  addEventListener(type: string, fn: Listener): void {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), fn])
  }

  send(data: string): void {
    if (this.readyState !== 1) throw new Error('not open')
    this.sent.push(JSON.parse(data))
  }

  close(code?: number, reason?: string): void {
    this.closedWith = { code, reason }
    this.readyState = 3
  }

  // ——— сторона сервера ———

  open(): void {
    this.readyState = 1
    this.fire('open', {})
  }

  recv(frame: unknown): void {
    this.fire('message', { data: typeof frame === 'string' ? frame : JSON.stringify(frame) })
  }

  ready(): void {
    this.recv({
      type: 'ready',
      payload: {
        user_id: 1,
        peer: null,
        server_time: '2026-01-01T00:00:00Z',
        calls: [],
        ringing: [],
      },
    })
  }

  serverClose(code: number): void {
    this.readyState = 3
    this.fire('close', { code, reason: '' })
  }

  private fire(type: string, ev: object): void {
    for (const fn of this.listeners.get(type) ?? []) fn(ev as Event)
  }
}

function setup() {
  const sockets: FakeSocket[] = []
  let online = true
  let handlers: { online(): void; offline(): void; visible(): void } | null = null
  const warn = vi.fn()
  const client = new WsClient({
    createSocket: (path) => {
      const s = new FakeSocket(path)
      sockets.push(s)
      return s
    },
    env: {
      isOnline: () => online,
      watch: (h) => {
        handlers = h
        return () => {
          handlers = null
        }
      },
    },
    random: () => 0.5,
    warn,
  })
  return {
    client,
    sockets,
    warn,
    last: () => sockets.at(-1)!,
    setOnline(value: boolean) {
      online = value
      if (value) handlers?.online()
      else handlers?.offline()
    },
    visible: () => handlers?.visible(),
    hasEnvWatch: () => handlers !== null,
  }
}

/** Подключиться и получить ready. */
function connected() {
  const t = setup()
  t.client.connectUser()
  t.last().open()
  t.last().ready()
  return t
}

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('WsClient: подключение', () => {
  it('connectUser → connecting, open только после ready, onReady recovered=false', () => {
    const t = setup()
    const onReady = vi.fn()
    t.client.onReady(onReady)
    t.client.connectUser()
    expect(t.client.status()).toEqual({ kind: 'connecting' })
    expect(t.last().path).toBe('/ws')
    t.last().open()
    expect(t.client.status()).toEqual({ kind: 'connecting' })
    t.last().ready()
    expect(t.client.status()).toEqual({ kind: 'open' })
    expect(onReady).toHaveBeenCalledWith(expect.objectContaining({ user_id: 1 }), {
      recovered: false,
    })
  })

  it('в onReady статус уже open и request можно слать сразу', () => {
    const t = setup()
    let statusInside: string | null = null
    t.client.onReady(() => {
      statusInside = t.client.status().kind
      void t.client.request('call.join', { chat_id: 10 }).catch(() => {})
    })
    t.client.connectUser()
    t.last().open()
    t.last().ready()
    expect(statusInside).toBe('open')
    expect(t.last().sent.at(-1)).toMatchObject({ type: 'call.join', payload: { chat_id: 10 } })
  })

  it('повторный connectUser не открывает второе соединение', () => {
    const t = setup()
    t.client.connectUser()
    t.client.connectUser()
    t.last().open()
    t.last().ready()
    t.client.connectUser()
    expect(t.sockets).toHaveLength(1)
  })

  it('гость: /ws/guest и первым кадром guest.auth', () => {
    const t = setup()
    t.client.connectGuest('tok')
    expect(t.last().path).toBe('/ws/guest')
    t.last().open()
    expect(t.last().sent[0]).toEqual({ type: 'guest.auth', payload: { guest_token: 'tok' } })
  })

  it('send без open — false, без очереди', () => {
    const t = setup()
    t.client.connectUser()
    t.last().open()
    expect(t.client.send({ type: 'typing', payload: { chat_id: 1 } })).toBe(false)
    t.last().ready()
    expect(t.client.send({ type: 'typing', payload: { chat_id: 1 } })).toBe(true)
    expect(t.last().sent).toEqual([{ type: 'typing', payload: { chat_id: 1 } }])
  })

  it('disconnect: idle, закрытие 1000, без повторов', () => {
    const t = connected()
    const socket = t.last()
    t.client.disconnect()
    expect(t.client.status()).toEqual({ kind: 'idle' })
    expect(socket.closedWith?.code).toBe(1000)
    vi.advanceTimersByTime(120_000)
    expect(t.sockets).toHaveLength(1)
    expect(t.hasEnvWatch()).toBe(false)
  })

  it('нет ready за отведённое время — переподключение', () => {
    const t = setup()
    t.client.connectUser()
    t.last().open()
    vi.advanceTimersByTime(CONNECT_TIMEOUT_MS)
    expect(t.sockets[0]!.closedWith?.code).toBe(4000)
    expect(t.client.status()).toMatchObject({ kind: 'reconnecting', attempt: 1 })
  })
})

describe('WsClient: коды закрытия и переподключение', () => {
  it('обрыв 1006 → reconnecting → open с recovered=true, счётчик сбрасывается', () => {
    const t = connected()
    const onReady = vi.fn()
    t.client.onReady(onReady)
    t.last().serverClose(1006)
    const status = t.client.status()
    expect(status).toMatchObject({ kind: 'reconnecting', attempt: 1 })
    expect(status.kind === 'reconnecting' && status.nextAt).toBe(Date.now() + 750)
    vi.advanceTimersByTime(750)
    expect(t.sockets).toHaveLength(2)
    expect(t.client.status()).toEqual({ kind: 'reconnecting', attempt: 1, nextAt: null })
    t.last().serverClose(1006)
    expect(t.client.status()).toMatchObject({ kind: 'reconnecting', attempt: 2 })
    vi.advanceTimersByTime(1500)
    t.last().open()
    t.last().ready()
    expect(t.client.status()).toEqual({ kind: 'open' })
    expect(onReady).toHaveBeenCalledWith(expect.anything(), { recovered: true })
    t.last().serverClose(1001)
    expect(t.client.status()).toMatchObject({ kind: 'reconnecting', attempt: 1 })
  })

  it.each([1000, 1001, 1008, 1009, 1011, 4408])('код %i — обычный повтор', (code) => {
    const t = connected()
    t.last().serverClose(code)
    expect(t.client.status()).toMatchObject({ kind: 'reconnecting', attempt: 1 })
  })

  it('4401 → closed auth, onAuthLost, без повторов', () => {
    const t = connected()
    const lost = vi.fn()
    t.client.onAuthLost(lost)
    t.last().serverClose(4401)
    expect(t.client.status()).toEqual({ kind: 'closed', reason: 'auth' })
    expect(lost).toHaveBeenCalledOnce()
    vi.advanceTimersByTime(120_000)
    expect(t.sockets).toHaveLength(1)
  })

  it('после closed connectUser подключается заново', () => {
    const t = connected()
    t.last().serverClose(4401)
    t.client.connectUser()
    expect(t.sockets).toHaveLength(2)
    expect(t.client.status()).toEqual({ kind: 'connecting' })
  })

  it('4401 у гостя → closed auth, но onAuthLost не вызывается', () => {
    const t = setup()
    const lost = vi.fn()
    t.client.onAuthLost(lost)
    t.client.connectGuest('bad')
    t.last().open()
    t.last().serverClose(4401)
    expect(t.client.status()).toEqual({ kind: 'closed', reason: 'auth' })
    expect(lost).not.toHaveBeenCalled()
  })

  it('4409 → closed replaced, без повторов', () => {
    const t = setup()
    t.client.connectGuest('tok')
    t.last().open()
    t.last().ready()
    t.last().serverClose(4409)
    expect(t.client.status()).toEqual({ kind: 'closed', reason: 'replaced' })
    vi.advanceTimersByTime(120_000)
    expect(t.sockets).toHaveLength(1)
  })

  it('4429 → повтор не раньше чем через 10 с, даже при внеочередной проверке', () => {
    const t = connected()
    t.last().serverClose(4429)
    const status = t.client.status()
    expect(status.kind === 'reconnecting' && status.nextAt).toBe(
      Date.now() + RATE_LIMITED_MIN_DELAY_MS,
    )
    t.visible()
    t.setOnline(true)
    vi.advanceTimersByTime(RATE_LIMITED_MIN_DELAY_MS - 1)
    expect(t.sockets).toHaveLength(1)
    vi.advanceTimersByTime(1)
    expect(t.sockets).toHaveLength(2)
  })

  it('задержка не превышает 30 с', () => {
    const t = connected()
    for (let i = 0; i < 12; i++) {
      t.last().serverClose(1006)
      const s = t.client.status()
      if (s.kind !== 'reconnecting' || s.nextAt === null) throw new Error('ожидали reconnecting')
      expect(s.nextAt - Date.now()).toBeLessThanOrEqual(RECONNECT_CAP_MS)
      vi.advanceTimersByTime(s.nextAt - Date.now())
    }
    expect(t.client.status()).toEqual({ kind: 'reconnecting', attempt: 12, nextAt: null })
  })

  it('видимость вкладки в reconnecting — попытка сразу', () => {
    const t = connected()
    t.last().serverClose(1006)
    vi.advanceTimersByTime(750)
    t.last().serverClose(1006)
    expect(t.sockets).toHaveLength(2)
    t.visible()
    expect(t.sockets).toHaveLength(3)
  })
})

describe('WsClient: сеть', () => {
  it('offline — пауза повторов, online — попытка сразу', () => {
    const t = connected()
    t.setOnline(false)
    // Открытое соединение не рвём: проверяем пингом.
    expect(t.client.status()).toEqual({ kind: 'open' })
    expect(t.last().sent.at(-1)).toEqual({ type: 'ping', payload: {} })
    t.last().serverClose(1006)
    expect(t.client.status()).toEqual({ kind: 'offline' })
    vi.advanceTimersByTime(120_000)
    expect(t.sockets).toHaveLength(1)
    t.setOnline(true)
    expect(t.sockets).toHaveLength(2)
  })

  it('offline во время ожидания повтора снимает таймер', () => {
    const t = connected()
    t.last().serverClose(1006)
    t.setOnline(false)
    expect(t.client.status()).toEqual({ kind: 'offline' })
    vi.advanceTimersByTime(120_000)
    expect(t.sockets).toHaveLength(1)
  })

  it('connect без сети — offline, по online подключается', () => {
    const t = setup()
    t.setOnline(false)
    t.client.connectUser()
    expect(t.client.status()).toEqual({ kind: 'offline' })
    expect(t.sockets).toHaveLength(0)
    t.setOnline(true)
    expect(t.client.status()).toEqual({ kind: 'connecting' })
  })
})

describe('WsClient: пульс', () => {
  it('ping каждые 25 с; pong сохраняет соединение', () => {
    const t = connected()
    vi.advanceTimersByTime(PING_INTERVAL_MS)
    expect(t.last().sent.filter((f) => f.type === 'ping')).toHaveLength(1)
    t.last().recv({ type: 'pong', payload: {} })
    vi.advanceTimersByTime(PONG_TIMEOUT_MS)
    expect(t.client.status()).toEqual({ kind: 'open' })
  })

  it('после ping 10 с тишины — соединение мёртвое, переподключение', () => {
    const t = connected()
    vi.advanceTimersByTime(PING_INTERVAL_MS)
    vi.advanceTimersByTime(PONG_TIMEOUT_MS)
    expect(t.sockets[0]!.closedWith?.code).toBe(4000)
    expect(t.client.status()).toMatchObject({ kind: 'reconnecting', attempt: 1 })
  })

  it('любой кадр после ping тоже считается ответом', () => {
    const t = connected()
    vi.advanceTimersByTime(PING_INTERVAL_MS)
    t.last().recv({ type: 'chat.typing', payload: { chat_id: 1, user_id: 2 } })
    vi.advanceTimersByTime(PONG_TIMEOUT_MS)
    expect(t.client.status()).toEqual({ kind: 'open' })
  })

  it('видимость вкладки и пробуждение после сна — немедленный ping', () => {
    const t = connected()
    t.visible()
    expect(t.last().sent.at(-1)).toEqual({ type: 'ping', payload: {} })
    t.last().recv({ type: 'pong', payload: {} })

    // Сон: часы ушли на минуту вперёд, таймеры за это время не срабатывали.
    vi.setSystemTime(Date.now() + 60_000)
    const before = t.last().sent.length
    vi.advanceTimersByTime(TICK_MS)
    expect(t.last().sent.length).toBe(before + 1)
    expect(t.last().sent.at(-1)).toEqual({ type: 'ping', payload: {} })
  })
})

describe('WsClient: кадры и request', () => {
  it('кадры доставляются синхронно и в порядке провода', () => {
    const t = connected()
    const seen: string[] = []
    t.client.on('message.new', (p) => seen.push(`m${p.message.id}`))
    t.client.on('chat.read', (p) => seen.push(`r${p.last_read_message_id}`))
    t.last().recv({ type: 'message.new', payload: { message: { id: 1 } } })
    t.last().recv({
      type: 'chat.read',
      payload: { chat_id: 1, user_id: 2, last_read_message_id: 1 },
    })
    t.last().recv({ type: 'message.new', payload: { message: { id: 2 } } })
    expect(seen).toEqual(['m1', 'r1', 'm2'])
  })

  it('onFrame получает события и ready с recovered, но не ack и pong', () => {
    const t = setup()
    const frames: [string, boolean][] = []
    t.client.onFrame((f, info) => frames.push([f.type, info.recovered]))
    t.client.connectUser()
    t.last().open()
    t.last().ready()
    t.last().recv({ type: 'pong', payload: {} })
    t.last().recv({ type: 'ack', payload: { id: 'x' } })
    t.last().recv({ type: 'chat.removed', payload: { chat_id: 5 } })
    expect(frames).toEqual([
      ['ready', false],
      ['chat.removed', false],
    ])
  })

  it('исключение подписчика не мешает остальным', () => {
    const t = connected()
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    const second = vi.fn()
    t.client.on('chat.removed', () => {
      throw new Error('boom')
    })
    t.client.on('chat.removed', second)
    t.last().recv({ type: 'chat.removed', payload: { chat_id: 5 } })
    expect(second).toHaveBeenCalledWith({ chat_id: 5 })
    expect(error).toHaveBeenCalled()
  })

  it('отписка работает', () => {
    const t = connected()
    const h = vi.fn()
    const off = t.client.on('chat.removed', h)
    off()
    t.last().recv({ type: 'chat.removed', payload: { chat_id: 5 } })
    expect(h).not.toHaveBeenCalled()
  })

  it('битый JSON и неизвестный тип не роняют клиент', () => {
    const t = connected()
    const h = vi.fn()
    t.client.on('chat.removed', h)
    t.last().recv('{not json')
    t.last().recv({ type: 'chat.exploded', payload: {} })
    t.last().recv({ type: 'chat.removed' })
    t.last().recv({ type: 'chat.removed', payload: { chat_id: 1 } })
    expect(t.warn).toHaveBeenCalledTimes(3)
    expect(h).toHaveBeenCalledOnce()
    expect(t.client.status()).toEqual({ kind: 'open' })
  })

  it('request: ack с тем же id → resolve', async () => {
    const t = connected()
    const p = t.client.request('call.join', { chat_id: 10 })
    const sent = t.last().sent.at(-1)!
    expect(sent.id).toBeTruthy()
    t.last().recv({ type: 'ack', payload: { id: 'other' } })
    t.last().recv({ type: 'ack', payload: { id: sent.id, call_id: 'c1' } })
    await expect(p).resolves.toEqual({ id: sent.id, call_id: 'c1' })
  })

  it('request: error с тем же id → reject WsRequestError с кодом сервера', async () => {
    const t = connected()
    const onError = vi.fn()
    t.client.on('error', onError)
    const p = t.client.request('call.join', { chat_id: 10 })
    const { id } = t.last().sent.at(-1)!
    t.last().recv({ type: 'error', payload: { id, code: 'room_full', message: 'Мест нет' } })
    await expect(p).rejects.toMatchObject({ code: 'room_full', message: 'Мест нет' })
    await expect(p).rejects.toBeInstanceOf(WsRequestError)
    expect(onError).not.toHaveBeenCalled()
  })

  it('error с id без ожидающей команды — не подписчикам, а в warn', async () => {
    const t = connected()
    const onError = vi.fn()
    const onFrame = vi.fn()
    t.client.on('error', onError)
    t.client.onFrame(onFrame)
    const p = t.client.request('call.leave', { call_id: 'c' }, { timeoutMs: 1000 })
    const { id } = t.last().sent.at(-1)!
    vi.advanceTimersByTime(1000)
    await expect(p).rejects.toMatchObject({ code: 'timeout' })
    t.last().recv({ type: 'error', payload: { id, code: 'internal', message: 'поздно' } })
    t.last().recv({ type: 'error', payload: { id: 'manual', code: 'bad_request', message: 'x' } })
    expect(onError).not.toHaveBeenCalled()
    expect(onFrame).not.toHaveBeenCalled()
    expect(t.warn).toHaveBeenCalledTimes(2)
  })

  it('error без id — подписчикам on("error")', () => {
    const t = connected()
    const onError = vi.fn()
    t.client.on('error', onError)
    t.last().recv({ type: 'error', payload: { code: 'bad_request', message: 'x' } })
    expect(onError).toHaveBeenCalledWith({ code: 'bad_request', message: 'x' })
  })

  it('request без соединения — сразу disconnected', async () => {
    const t = setup()
    await expect(t.client.request('call.leave', { call_id: 'c' })).rejects.toMatchObject({
      code: 'disconnected',
    })
  })

  it('обрыв и disconnect отклоняют ожидающие request', async () => {
    const t = connected()
    const a = t.client.request('call.leave', { call_id: 'c' })
    t.last().serverClose(1006)
    await expect(a).rejects.toMatchObject({ code: 'disconnected' })

    const u = connected()
    const b = u.client.request('call.leave', { call_id: 'c' })
    u.client.disconnect()
    await expect(b).rejects.toMatchObject({ code: 'disconnected' })
  })

  it('request: тайм-аут', async () => {
    const t = connected()
    const p = t.client.request('call.leave', { call_id: 'c' }, { timeoutMs: 1000 })
    vi.advanceTimersByTime(1000)
    await expect(p).rejects.toMatchObject({ code: 'timeout' })
  })
})
