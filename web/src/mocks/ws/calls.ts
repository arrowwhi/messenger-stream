// Подставной сервер звонков (`npm run dev:mock`), общий для вкладок браузера. Правила —
// api/PROTOCOL.md (разделы 4, 5, 9): комнаты — MockRoom из rtc/dev (по одной на чат),
// личный вызов (`call.invite / ring / accept / decline / cancel`, «нет ответа» через 45 с,
// «занят»), `call.summary` участникам чата, `ready.calls` / `ready.ringing`, чат звонка.
//
// Сервера нет, поэтому звонки держит одна вкладка-«хозяин» — та, что получила блокировку
// Web Locks (как rtc/dev/broadcast.ts). Остальные вкладки шлют ей кадры своих соединений
// через BroadcastChannel и получают ответы адресно (по id соединения) или «всем вкладкам
// пользователя». Хозяин закрылся — блокировку берёт следующая вкладка, поднимает пустой
// мир звонков и рассылает `reset`: вкладки рвут свои соединения (1006), как при рестарте.
//
// У каждой вкладки свой db (данные — те же сиды): хозяин берёт из своего состав чата и
// собеседника. Чаты, созданные в другой вкладке, хозяину неизвестны — звонок в них не начать.
// Гостевая ссылка в подставном режиме — ошибка (mocks/rest/handlers.ts).

import type {
  CallRingPayload,
  CallSummary,
  ClientMessage,
  ServerMessage,
  WsErrorCode,
} from '../../api/generated/ws'
import {
  MockRoom,
  type RoomClientFrame,
  type RoomConn,
  type RoomServerFrame,
} from '../../rtc/dev/room'
import { db } from '../db'

const CHANNEL = 'stream-mock-calls'
const LOCK = 'stream-mock-calls-host'
/** Вызов звонит столько, мс (потом `no_answer`). */
const RING_MS = 45_000

export type CallFrame = Extract<ClientMessage, { type: `call.${string}` }>

/** Кто прислал кадр: пользователь соединения. */
export interface CallCaller {
  userId: number
  name: string
}

/** Сторона вкладки: доставка кадров своим соединениям. Реализует mocks/ws/server.ts. */
export interface CallTab {
  /** Кадр соединению с этим id, если оно в этой вкладке. */
  deliver(connId: string, frame: ServerMessage): void
  /** Кадр всем соединениям пользователя в этой вкладке (кроме `exceptConn`). */
  toUser(userId: number, frame: ServerMessage, exceptConn?: string): void
  /** `call.summary` соединениям участников чата в этой вкладке. */
  summary(chatId: number, call: CallSummary | null): void
  /** Хозяин сменился (мир звонков пуст): оборвать свои соединения, как при рестарте. */
  reset(): void
}

interface Ring {
  callId: string
  chatId: number
  fromId: number
  toId: number
  expiresAt: string
  /** Комната вызова; null — вызов из сценария без настоящего звонящего. */
  room: MockRoom | null
  timer: ReturnType<typeof setTimeout>
}

type Msg =
  | { t: 'c2s'; conn: string; caller: CallCaller; frame: CallFrame }
  | { t: 'bye'; conn: string }
  | { t: 'phantom'; chatId: number; fromId: number; toId: number }
  | { t: 's2c'; conn: string; frame: ServerMessage }
  | { t: 'user'; userId: number; frame: ServerMessage; except?: string }
  | { t: 'summary'; chatId: number; call: CallSummary | null }
  | { t: 'world'; calls: CallSummary[]; ringing: { toId: number; ring: CallRingPayload }[] }
  | { t: 'reset' }

const ERROR_TEXT: Partial<Record<WsErrorCode, string>> = {
  not_found: 'Звонок не найден',
  not_in_call: 'Вы не в звонке',
  busy: 'Уже идёт вызов или звонок',
  call_ended: 'Вызов уже закончился',
  forbidden: 'Нет прав',
  bad_request: 'Кадр не по схеме',
}

let seq = 0
function newCallId(): string {
  return typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : `mock-call-${Date.now()}-${++seq}`
}

/** Мир звонков: живёт во вкладке-хозяине. */
class World {
  readonly rooms = new Map<number, MockRoom>()
  readonly rings = new Map<string, Ring>()
  private readonly conns = new Map<string, RoomConn & { userId: number }>()

  constructor(private readonly hub: CallHub) {}

  handle(connId: string, caller: CallCaller, frame: CallFrame): void {
    const conn = this.conn(connId, caller)
    switch (frame.type) {
      case 'call.join':
        return this.join(conn, frame)
      case 'call.invite':
        return this.invite(conn, frame.id, frame.payload.chat_id)
      case 'call.accept':
        return this.accept(conn, frame.id, frame.payload.call_id)
      case 'call.decline':
        return this.decline(conn, frame.id, frame.payload.call_id)
      case 'call.cancel':
        return this.cancel(conn, frame.id, frame.payload.call_id)
      case 'call.leave':
      case 'call.signal':
      case 'call.media':
      case 'call.screen.start':
      case 'call.screen.stop':
      case 'call.chat.send': {
        const room = this.roomByCall(frame.payload.call_id)
        if (!room) return this.error(conn, frame.id, 'not_in_call')
        room.handle(conn, frame as RoomClientFrame)
        return
      }
    }
  }

  bye(connId: string): void {
    const conn = this.conns.get(connId)
    if (!conn) return
    this.conns.delete(connId)
    for (const room of this.rooms.values()) room.disconnect(conn)
  }

  /** Входящий вызов из сценария dev-панели: звонящего нет, принятие сразу завершает звонок. */
  phantom(chatId: number, fromId: number, toId: number): void {
    const callId = newCallId()
    this.startRing({ callId, chatId, fromId, toId, room: null })
  }

  /** `ready.calls` и `ready.ringing` для всех вкладок. */
  world(): Extract<Msg, { t: 'world' }> {
    const calls = [...this.rooms.values()]
      .filter((r) => r.state === 'active')
      .flatMap((r) => r.summaries())
    const ringing: { toId: number; ring: CallRingPayload }[] = []
    for (const r of this.rings.values()) {
      const ring = this.ringPayload(r)
      if (ring) ringing.push({ toId: r.toId, ring })
    }
    return { t: 'world', calls, ringing }
  }

  // ——— команды ———

  private join(conn: RoomConn, frame: Extract<CallFrame, { type: 'call.join' }>): void {
    const chatId = frame.payload.chat_id
    // Без chat_id входит только гость — его этот сервер не ведёт.
    if (chatId === undefined) return this.error(conn, frame.id, 'bad_request')
    let room = this.rooms.get(chatId)
    if (!room) {
      const chat = db.chat(conn.identity.userId!, chatId)
      if (!chat) return this.error(conn, frame.id, 'not_found')
      // Личный звонок начинается вызовом; call.join — только повторный вход (см. MockRoom).
      if (chat.type === 'direct') return this.error(conn, frame.id, 'call_ended')
      room = this.newRoom(chatId, 'group', chat.title)
    }
    room.handle(conn, frame as RoomClientFrame)
  }

  private invite(
    conn: RoomConn & { userId: number },
    id: string | undefined,
    chatId: number,
  ): void {
    const chat = db.chat(conn.userId, chatId)
    if (!chat) return this.error(conn, id, 'not_found')
    if (chat.type !== 'direct' || !chat.peer) return this.error(conn, id, 'forbidden')
    const callee = chat.peer.id
    const hasRing = (userId: number) =>
      [...this.rings.values()].some((r) => r.fromId === userId || r.toId === userId)
    // Свой неотвеченный вызов или в чате уже идёт вызов/звонок — error busy.
    if (hasRing(conn.userId) || this.rooms.get(chatId)?.callId) {
      return this.error(conn, id, 'busy')
    }
    const room = this.newRoom(chatId, 'direct', null)
    room.admit(conn, id) // call.state (ringing), затем ack {call_id} — как у сервера
    const callId = room.callId
    if (!callId) return
    // Вызываемый занят другим неотвеченным вызовом — звонящему сразу busy, ему ничего.
    if (hasRing(callee)) {
      room.end('busy')
      return
    }
    this.startRing({ callId, chatId, fromId: conn.userId, toId: callee, room })
  }

  private accept(
    conn: RoomConn & { userId: number },
    id: string | undefined,
    callId: string,
  ): void {
    const ring = this.rings.get(callId)
    if (!ring || ring.toId !== conn.userId) return this.error(conn, id, 'call_ended')
    this.stopRing(ring)
    // Остальным вкладкам вызываемого — «отвечен в другой вкладке».
    this.hub.toUser(
      ring.toId,
      {
        type: 'call.ended',
        payload: { call_id: callId, chat_id: ring.chatId, reason: 'answered_elsewhere' },
      },
      conn.id,
    )
    const room = ring.room
    if (!room || !room.callId) {
      // Вызов из сценария: разговора нет — звонок сразу завершается.
      this.ack(conn, id, callId)
      this.hub.deliver(conn.id, {
        type: 'call.ended',
        payload: { call_id: callId, chat_id: ring.chatId, reason: 'ended' },
      })
      return
    }
    // В активном звонке: принятие выводит из него (там — call.peer.left {left}).
    for (const other of this.rooms.values()) {
      if (other === room) continue
      const place = other.placeOfKey(conn.identity.key)
      if (place) other.kick(place)
    }
    room.activate()
    room.admit(conn, id)
  }

  private decline(
    conn: RoomConn & { userId: number },
    id: string | undefined,
    callId: string,
  ): void {
    const ring = this.rings.get(callId)
    if (!ring || ring.toId !== conn.userId) return this.error(conn, id, 'call_ended')
    this.stopRing(ring)
    this.ack(conn, id)
    this.hub.toUser(
      ring.toId,
      {
        type: 'call.ended',
        payload: { call_id: callId, chat_id: ring.chatId, reason: 'declined_elsewhere' },
      },
      conn.id,
    )
    ring.room?.end('declined')
  }

  private cancel(
    conn: RoomConn & { userId: number },
    id: string | undefined,
    callId: string,
  ): void {
    const ring = this.rings.get(callId)
    if (!ring || ring.fromId !== conn.userId) return this.error(conn, id, 'call_ended')
    this.stopRing(ring)
    this.ack(conn, id)
    this.hub.toUser(ring.toId, {
      type: 'call.ended',
      payload: { call_id: callId, chat_id: ring.chatId, reason: 'cancelled' },
    })
    ring.room?.end('cancelled')
  }

  // ——— вызовы ———

  private startRing(r: Omit<Ring, 'timer' | 'expiresAt'>): void {
    const ring: Ring = {
      ...r,
      expiresAt: new Date(Date.now() + RING_MS).toISOString(),
      timer: setTimeout(() => {
        if (this.rings.get(ring.callId) !== ring) return
        this.stopRing(ring)
        this.hub.toUser(ring.toId, {
          type: 'call.ended',
          payload: { call_id: ring.callId, chat_id: ring.chatId, reason: 'no_answer' },
        })
        ring.room?.end('no_answer')
      }, RING_MS),
    }
    this.rings.set(ring.callId, ring)
    const payload = this.ringPayload(ring)
    if (payload) this.hub.toUser(ring.toId, { type: 'call.ring', payload })
    this.hub.changed()
  }

  private stopRing(ring: Ring): void {
    clearTimeout(ring.timer)
    this.rings.delete(ring.callId)
    this.hub.changed()
  }

  private ringPayload(r: Ring): CallRingPayload | null {
    const from = db.user(r.fromId)
    return from ? { call_id: r.callId, chat_id: r.chatId, from, expires_at: r.expiresAt } : null
  }

  // ——— комнаты ———

  private newRoom(chatId: number, kind: 'group' | 'direct', title: string | null): MockRoom {
    const room = new MockRoom({
      chatId,
      kind,
      title,
      onChange: (r) => {
        // Личный вызов в чате не виден, пока его не приняли.
        if (r.kind === 'direct' && r.state === 'ringing' && r.callId) return
        this.hub.summary(chatId, r.summaries()[0] ?? null)
        this.hub.changed()
      },
      onClose: (r, callId, reason) => {
        if (this.rooms.get(chatId) === r) this.rooms.delete(chatId)
        // Звонящий вышел, не дождавшись ответа, — вызов отменён.
        const ring = this.rings.get(callId)
        if (ring && reason !== 'busy') {
          this.stopRing(ring)
          this.hub.toUser(ring.toId, {
            type: 'call.ended',
            payload: { call_id: callId, chat_id: chatId, reason: 'cancelled' },
          })
        }
      },
    })
    this.rooms.set(chatId, room)
    return room
  }

  private roomByCall(callId: string): MockRoom | undefined {
    for (const room of this.rooms.values()) if (room.callId === callId) return room
    return undefined
  }

  private conn(connId: string, caller: CallCaller): RoomConn & { userId: number } {
    let conn = this.conns.get(connId)
    if (!conn) {
      conn = {
        id: connId,
        userId: caller.userId,
        identity: {
          key: `u${caller.userId}`,
          userId: caller.userId,
          name: caller.name,
          isGuest: false,
        },
        deliver: (frame: RoomServerFrame) => this.hub.deliver(connId, frame as ServerMessage),
      }
      this.conns.set(connId, conn)
    }
    return conn
  }

  private ack(conn: RoomConn, id: string | undefined, callId?: string): void {
    if (id === undefined) return
    this.hub.deliver(conn.id, {
      type: 'ack',
      payload: callId ? { id, call_id: callId } : { id },
    })
  }

  private error(conn: RoomConn, id: string | undefined, code: WsErrorCode): void {
    const message = ERROR_TEXT[code] ?? code
    this.hub.deliver(conn.id, {
      type: 'error',
      payload: id === undefined ? { code, message } : { id, code, message },
    })
  }
}

/** Связь вкладки с хозяином мира звонков. */
export class CallHub {
  private bc: BroadcastChannel | null = null
  private world: World | null = null
  private decided = false
  private buffer: Msg[] = []
  private worldPosted = false
  /** Последнее известное состояние мира (для ready и Chat.call во вкладках-не-хозяевах). */
  private known: Extract<Msg, { t: 'world' }> = { t: 'world', calls: [], ringing: [] }

  constructor(private readonly tab: CallTab) {
    if (typeof BroadcastChannel === 'undefined') {
      this.becomeHost(false)
      this.decided = true
      return
    }
    this.bc = new BroadcastChannel(CHANNEL)
    this.bc.onmessage = (e: MessageEvent<Msg>) => this.onMessage(e.data)
    if (typeof navigator !== 'undefined' && navigator.locks) {
      // Сначала без ожидания: сразу узнаём, свободна ли роль хозяина; если нет — в очередь.
      void navigator.locks.request(LOCK, { ifAvailable: true }, (lock) => {
        if (lock) return this.holdAsHost()
        this.decide()
        void navigator.locks.request(LOCK, () => this.holdAsHost())
        return undefined
      })
    } else {
      this.becomeHost(false)
      this.decide()
    }
  }

  get isHost(): boolean {
    return this.world !== null
  }

  // ——— сторона вкладки ———

  /** Кадр `call.*` соединения этой вкладки. */
  handle(connId: string, caller: CallCaller, frame: CallFrame): void {
    this.toHost({ t: 'c2s', conn: connId, caller, frame })
  }

  /** Соединение этой вкладки закрылось (место в комнате удерживается 30 с). */
  bye(connId: string): void {
    this.toHost({ t: 'bye', conn: connId })
  }

  /** Входящий вызов из сценария dev-панели (звонящего нет). */
  phantomRing(chatId: number, fromId: number, toId: number): void {
    this.toHost({ t: 'phantom', chatId, fromId, toId })
  }

  /** Идущие звонки (все чаты; вкладка сама фильтрует по участию) и входящие пользователя. */
  readyFor(userId: number): { calls: CallSummary[]; ringing: CallRingPayload[] } {
    const w = this.world ? this.world.world() : this.known
    return {
      calls: w.calls,
      ringing: w.ringing.filter((r) => r.toId === userId).map((r) => r.ring),
    }
  }

  /** Идущий звонок чата для `Chat.call` (REST). */
  callOf(chatId: number): CallSummary | null {
    const w = this.world ? this.world.world() : this.known
    return w.calls.find((c) => c.chat_id === chatId) ?? null
  }

  // ——— сторона хозяина (вызывает World) ———

  deliver(connId: string, frame: ServerMessage): void {
    this.tab.deliver(connId, frame)
    this.post({ t: 's2c', conn: connId, frame })
  }

  toUser(userId: number, frame: ServerMessage, except?: string): void {
    this.tab.toUser(userId, frame, except)
    this.post({ t: 'user', userId, frame, ...(except ? { except } : {}) })
  }

  summary(chatId: number, call: CallSummary | null): void {
    this.tab.summary(chatId, call)
    this.post({ t: 'summary', chatId, call })
  }

  /** Состояние мира изменилось — разослать вкладкам (раз за задачу). */
  changed(): void {
    if (this.worldPosted) return
    this.worldPosted = true
    queueMicrotask(() => {
      this.worldPosted = false
      if (this.world) this.post(this.world.world())
    })
  }

  // ——— внутреннее ———

  private holdAsHost(): Promise<void> {
    this.becomeHost(this.decided)
    this.decide()
    return new Promise<void>(() => {}) // держим блокировку до закрытия вкладки
  }

  private becomeHost(takeover: boolean): void {
    this.world = new World(this)
    // Пустой мир: вкладки получают его состояние, затем reset (как рестарт сервера).
    this.post(this.world.world())
    this.post({ t: 'reset' })
    if (takeover) this.tab.reset()
  }

  private decide(): void {
    if (this.decided) return
    this.decided = true
    const pending = this.buffer
    this.buffer = []
    for (const m of pending) this.toHost(m)
  }

  private toHost(m: Msg): void {
    if (!this.decided) {
      this.buffer.push(m)
      return
    }
    if (this.world) this.hostHandle(m)
    else this.post(m)
  }

  private hostHandle(m: Msg): void {
    const w = this.world!
    switch (m.t) {
      case 'c2s':
        w.handle(m.conn, m.caller, m.frame)
        return
      case 'bye':
        w.bye(m.conn)
        return
      case 'phantom':
        w.phantom(m.chatId, m.fromId, m.toId)
        return
    }
  }

  private onMessage(m: Msg): void {
    switch (m.t) {
      case 'c2s':
      case 'bye':
      case 'phantom':
        if (this.world) this.hostHandle(m)
        return
      case 's2c':
        this.tab.deliver(m.conn, m.frame)
        return
      case 'user':
        this.tab.toUser(m.userId, m.frame, m.except)
        return
      case 'summary':
        this.tab.summary(m.chatId, m.call)
        return
      case 'world':
        this.known = m
        return
      case 'reset':
        if (!this.world) this.tab.reset()
        return
    }
  }

  private post(m: Msg): void {
    this.bc?.postMessage(m)
  }
}
