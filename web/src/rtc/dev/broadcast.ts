// Транспорт BroadcastChannel: участники в разных вкладках одного браузера.
// Сервера нет, поэтому комнату держит одна вкладка-«хозяин» — та, что получила
// блокировку Web Locks. Остальные шлют ей кадры через BroadcastChannel и получают
// ответы адресно (по id соединения). Хозяин закрылся — блокировку получает следующая
// вкладка, поднимает пустую комнату и рассылает `reset`: все клиенты переживают это как
// обрыв и восстановление канала (как рестарт сервера) и входят заново.

import type { CallSummary } from '@/api/generated/ws'
import { DevSignalingChannel } from './clientChannel'
import {
  MockRoom,
  type MockRoomOptions,
  type RoomClientFrame,
  type RoomConn,
  type RoomIdentity,
  type RoomServerFrame,
} from './room'

const CHANNEL = 'stream-rtc-dev'
const LOCK = 'stream-rtc-dev-room'

type Msg =
  | { t: 'c2s'; conn: string; identity: RoomIdentity; frame: RoomClientFrame }
  | { t: 's2c'; conn: string; frame: RoomServerFrame }
  | { t: 'bye'; conn: string }
  | { t: 'reset' }
  | { t: 'room'; calls: CallSummary[] }

export class BroadcastRoomHub {
  isHost = false
  room: MockRoom | null = null
  private bc = new BroadcastChannel(CHANNEL)
  private local = new Map<string, DevSignalingChannel>()
  private serverConns = new Map<string, RoomConn>()
  private onHostChange: (() => void) | null = null
  /** Последнее известное состояние комнаты хозяина (для `ready.calls`). */
  private remoteCalls: CallSummary[] = []
  private roomPostScheduled = false
  /** Пока неизвестно, хозяин ли мы, кадры копятся (иначе первый вход первой вкладки потеряется). */
  private decided = false
  private buffer: { connId: string; identity: RoomIdentity; frame: RoomClientFrame }[] = []

  constructor(private readonly roomOpts: MockRoomOptions = {}) {
    this.bc.onmessage = (e: MessageEvent<Msg>) => this.onMessage(e.data)
    if (typeof navigator !== 'undefined' && navigator.locks) {
      // Сначала без ожидания: сразу узнаём, свободна ли комната; если нет — встаём в очередь.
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
    addEventListener('pagehide', () => {
      for (const id of this.local.keys()) this.bc.postMessage({ t: 'bye', conn: id } satisfies Msg)
    })
  }

  /** Подписка на смену хозяина (для подписи на dev-странице). */
  setHostListener(fn: (() => void) | null): void {
    this.onHostChange = fn
  }

  connect(identity: RoomIdentity): DevSignalingChannel {
    let connId = newConnId()
    const channel: DevSignalingChannel = new DevSignalingChannel({
      post: (frame) => this.toServer(connId, identity, frame),
      disconnect: () => {
        this.bye(connId)
        this.local.delete(connId)
        connId = newConnId()
        this.local.set(connId, channel)
      },
      reconnect: () => {},
      calls: () => (this.isHost && this.room ? this.room.summaries() : this.remoteCalls),
      userId: identity.userId,
    })
    this.local.set(connId, channel)
    return channel
  }

  close(): void {
    for (const id of this.local.keys()) this.bye(id)
    this.bc.close()
  }

  private holdAsHost(): Promise<void> {
    // Перехват у закрывшейся вкладки (а не старт) — свои клиенты тоже переподключаются.
    this.becomeHost(this.decided)
    this.decide()
    return new Promise<void>(() => {}) // держим блокировку до закрытия вкладки
  }

  private decide(): void {
    if (this.decided) return
    this.decided = true
    const pending = this.buffer
    this.buffer = []
    for (const m of pending) this.toServer(m.connId, m.identity, m.frame)
  }

  private becomeHost(takeover: boolean): void {
    this.isHost = true
    this.room = new MockRoom({
      ...this.roomOpts,
      onFrame: (dir, frame) => {
        this.roomOpts.onFrame?.(dir, frame)
        this.scheduleRoomPost()
      },
    })
    this.serverConns.clear()
    // Сначала состояние (пустая комната), потом reset: клиенты увидят в ready, что звонка нет.
    this.bc.postMessage({ t: 'room', calls: [] } satisfies Msg)
    this.bc.postMessage({ t: 'reset' } satisfies Msg)
    if (takeover) this.resetLocalClients()
    this.onHostChange?.()
  }

  private resetLocalClients(): void {
    for (const ch of [...this.local.values()]) {
      if (!ch.online) continue
      ch.drop()
      ch.connect()
    }
  }

  private scheduleRoomPost(): void {
    if (this.roomPostScheduled) return
    this.roomPostScheduled = true
    queueMicrotask(() => {
      this.roomPostScheduled = false
      if (this.room) this.bc.postMessage({ t: 'room', calls: this.room.summaries() } satisfies Msg)
    })
  }

  private toServer(connId: string, identity: RoomIdentity, frame: RoomClientFrame): void {
    if (!this.decided) {
      this.buffer.push({ connId, identity, frame })
      return
    }
    if (this.isHost) this.hostHandle(connId, identity, frame)
    else this.bc.postMessage({ t: 'c2s', conn: connId, identity, frame } satisfies Msg)
  }

  private bye(connId: string): void {
    if (this.isHost) this.hostBye(connId)
    else this.bc.postMessage({ t: 'bye', conn: connId } satisfies Msg)
  }

  private onMessage(m: Msg): void {
    switch (m.t) {
      case 'c2s':
        if (this.isHost) this.hostHandle(m.conn, m.identity, m.frame)
        break
      case 'bye':
        if (this.isHost) this.hostBye(m.conn)
        break
      case 's2c':
        this.local.get(m.conn)?.receive(m.frame)
        break
      case 'room':
        this.remoteCalls = m.calls
        break
      case 'reset':
        if (!this.isHost) this.resetLocalClients()
        break
    }
  }

  private hostHandle(connId: string, identity: RoomIdentity, frame: RoomClientFrame): void {
    let conn = this.serverConns.get(connId)
    if (!conn) {
      conn = {
        id: connId,
        identity,
        deliver: (f) => {
          const ch = this.local.get(connId)
          if (ch) ch.receive(f)
          else this.bc.postMessage({ t: 's2c', conn: connId, frame: f } satisfies Msg)
        },
      }
      this.serverConns.set(connId, conn)
    }
    this.room!.handle(conn, frame)
  }

  private hostBye(connId: string): void {
    const conn = this.serverConns.get(connId)
    if (!conn) return
    this.serverConns.delete(connId)
    this.room!.disconnect(conn)
  }
}

function newConnId(): string {
  return `b${Math.random().toString(36).slice(2, 10)}`
}
