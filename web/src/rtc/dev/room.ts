// Подставная комната звонка: повторяет правила сервера из api/PROTOCOL.md (разделы 5–7)
// для dev-страницы /__rtc и юнит-тестов. Только для разработки — в прод-сборку не попадает.

import type {
  CallPeer,
  CallState,
  CallSummary,
  ServerAck,
  ServerError,
  WsErrorCode,
} from '@/api/generated/ws'
import type { CallClientFrame, CallServerFrame } from '../signaling'

export type RoomServerFrame = CallServerFrame | ServerAck | ServerError
export type RoomClientFrame = CallClientFrame & { id?: string }

export interface RoomIdentity {
  /** Стабильный ключ человека: `u<userId>` или токен гостя. По нему работает «одно место на человека». */
  key: string
  userId: number | null
  name: string
  isGuest: boolean
}

/** Серверная сторона одного соединения клиента. */
export interface RoomConn {
  readonly id: string
  readonly identity: RoomIdentity
  deliver(frame: RoomServerFrame): void
}

interface Place {
  peer: CallPeer
  conn: RoomConn | null
  holdTimer: ReturnType<typeof setTimeout> | null
}

export interface MockRoomOptions {
  chatId?: number
  capacity?: number
  /** Удержание места при обрыве, мс (по протоколу 30 с). */
  holdMs?: number
  now?: () => Date
  peerId?: () => string
  callId?: () => string
  /** Наблюдатель за кадрами для счётчиков dev-страницы. */
  onFrame?(dir: 'in' | 'out', frame: RoomServerFrame | RoomClientFrame): void
}

let seq = 0
function randomPeerId(): string {
  const abc = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'
  let s = ''
  for (let i = 0; i < 20; i++) s += abc[Math.floor(Math.random() * abc.length)]
  return s
}
function randomUuid(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) return crypto.randomUUID()
  return `00000000-0000-4000-8000-${String(++seq).padStart(12, '0')}`
}

export class MockRoom {
  readonly chatId: number
  readonly capacity: number
  callId: string | null = null
  startedAt: string | null = null
  sharer: string | null = null
  /** Порядок вставки = порядок входа. */
  readonly places = new Map<string, Place>()
  private readonly opts: MockRoomOptions

  constructor(opts: MockRoomOptions = {}) {
    this.opts = opts
    this.chatId = opts.chatId ?? 10
    this.capacity = opts.capacity ?? 5
  }

  get holdMs(): number {
    return this.opts.holdMs ?? 30_000
  }

  /** Обработать кадр клиента. */
  handle(conn: RoomConn, frame: RoomClientFrame): void {
    this.opts.onFrame?.('in', frame)
    switch (frame.type) {
      case 'call.join':
        return this.join(conn, frame)
      case 'call.leave':
        return this.withPlace(conn, frame, (peerId) => {
          this.ack(conn, frame)
          this.remove(peerId, 'left', false)
        })
      case 'call.signal':
        return this.withPlace(conn, frame, (peerId) => {
          const to = this.places.get(frame.payload.to_peer_id)
          if (!to || frame.payload.call_id !== this.callId)
            return this.error(conn, frame, 'not_in_call')
          if (JSON.stringify(frame).length > 64 * 1024)
            return this.error(conn, frame, 'bad_request')
          this.ack(conn, frame)
          if (to.conn)
            this.send(to.conn, {
              type: 'call.signal',
              payload: {
                call_id: this.callId,
                from_peer_id: peerId,
                kind: frame.payload.kind,
                data: frame.payload.data,
              },
            })
        })
      case 'call.media':
        return this.withPlace(conn, frame, (peerId, place) => {
          place.peer = {
            ...place.peer,
            muted: frame.payload.muted,
            mic_available: frame.payload.mic_available,
          }
          this.ack(conn, frame)
          this.broadcast(
            { type: 'call.peer.updated', payload: { call_id: this.callId!, peer: place.peer } },
            peerId,
          )
        })
      case 'call.screen.start':
        return this.withPlace(conn, frame, (peerId, place) => {
          if (place.peer.is_guest) return this.error(conn, frame, 'forbidden')
          if (this.sharer && this.sharer !== peerId) return this.error(conn, frame, 'screen_busy')
          this.ack(conn, frame)
          this.setSharer(peerId)
        })
      case 'call.screen.stop':
        return this.withPlace(conn, frame, (peerId) => {
          this.ack(conn, frame)
          if (this.sharer === peerId) this.setSharer(null)
        })
    }
  }

  /** Соединение оборвалось: место удерживается `holdMs`. */
  disconnect(conn: RoomConn): void {
    const entry = this.placeOf(conn)
    if (!entry) return
    const [peerId, place] = entry
    place.conn = null
    place.peer = { ...place.peer, reconnecting: true }
    this.broadcast({
      type: 'call.peer.updated',
      payload: { call_id: this.callId!, peer: place.peer },
    })
    place.holdTimer = setTimeout(() => {
      place.holdTimer = null
      if (this.places.get(peerId) === place && !place.conn) this.remove(peerId, 'lost', false)
    }, this.holdMs)
  }

  /** Вывести участника (как при удалении из группы): `peer.left {left}` всем, включая его. */
  kick(peerId: string): void {
    if (this.places.has(peerId)) this.remove(peerId, 'left', true)
  }

  /** Сводки идущих звонков для `ready.calls`. */
  summaries(): CallSummary[] {
    if (!this.callId || !this.startedAt) return []
    return [
      {
        call_id: this.callId,
        chat_id: this.chatId,
        kind: 'group',
        count: this.places.size,
        capacity: 5,
        participants: [],
        started_at: this.startedAt,
      },
    ]
  }

  /** Состояние для dev-страницы и тестов. */
  peers(): CallPeer[] {
    return [...this.places.values()].map((p) => p.peer)
  }

  // ---------- внутреннее ----------

  private join(conn: RoomConn, frame: Extract<RoomClientFrame, { type: 'call.join' }>): void {
    const id = conn.identity
    if (!id.isGuest && frame.payload.chat_id !== this.chatId)
      return this.error(conn, frame, 'not_found')
    if (id.isGuest && !this.callId) return this.error(conn, frame, 'call_ended')
    // Одно место на человека: прежнее (другая вкладка или удержанное после обрыва) заменяется.
    let replaced: string | null = null
    for (const [peerId, place] of this.places) {
      if (place.conn === conn || this.keyOf(place) === id.key) replaced = peerId
    }
    if (!replaced && this.places.size >= this.capacity) return this.error(conn, frame, 'room_full')
    if (!this.callId) {
      this.callId = (this.opts.callId ?? randomUuid)()
      this.startedAt = this.now()
    }
    if (replaced) this.remove(replaced, 'replaced', true)
    const peer: CallPeer = {
      peer_id: (this.opts.peerId ?? randomPeerId)(),
      user_id: id.userId,
      is_guest: id.isGuest,
      name: id.name,
      muted: false,
      mic_available: true,
      reconnecting: false,
      joined_at: this.now(),
    }
    this.places.set(peer.peer_id, { peer, conn, holdTimer: null })
    this.keys.set(peer.peer_id, id.key)
    this.ack(conn, frame, this.callId)
    this.send(conn, { type: 'call.state', payload: this.stateFor(peer.peer_id) })
    this.broadcast(
      { type: 'call.peer.joined', payload: { call_id: this.callId, peer } },
      peer.peer_id,
    )
  }

  private keys = new Map<string, string>()

  private keyOf(place: Place): string | undefined {
    return this.keys.get(place.peer.peer_id)
  }

  private remove(peerId: string, reason: 'left' | 'lost' | 'replaced', includeSelf: boolean): void {
    const place = this.places.get(peerId)
    if (!place || !this.callId) return
    if (place.holdTimer) clearTimeout(place.holdTimer)
    const callId = this.callId
    if (includeSelf && place.conn)
      this.send(place.conn, {
        type: 'call.peer.left',
        payload: { call_id: callId, peer_id: peerId, reason },
      })
    this.places.delete(peerId)
    this.keys.delete(peerId)
    this.broadcast({
      type: 'call.peer.left',
      payload: { call_id: callId, peer_id: peerId, reason },
    })
    if (this.sharer === peerId) this.setSharer(null)
    if (reason === 'replaced') return
    // Выход последнего пользователя закрывает комнату; гости одни её не держат.
    const users = [...this.places.values()].filter((p) => !p.peer.is_guest)
    if (users.length === 0) this.close()
  }

  private close(): void {
    const callId = this.callId
    if (!callId) return
    for (const place of this.places.values()) {
      if (place.holdTimer) clearTimeout(place.holdTimer)
      if (place.conn)
        this.send(place.conn, {
          type: 'call.ended',
          payload: { call_id: callId, chat_id: this.chatId, reason: 'ended' },
        })
    }
    this.places.clear()
    this.keys.clear()
    this.callId = null
    this.startedAt = null
    this.sharer = null
  }

  private setSharer(peerId: string | null): void {
    this.sharer = peerId
    this.broadcast({ type: 'call.screen', payload: { call_id: this.callId!, peer_id: peerId } })
  }

  private stateFor(selfPeerId: string): CallState {
    return {
      call_id: this.callId!,
      chat_id: this.chatId,
      kind: 'group',
      state: 'active',
      title: 'Dev-комната',
      started_at: this.startedAt!,
      capacity: 5,
      self_peer_id: selfPeerId,
      peers: this.peers() as CallState['peers'],
      screen_peer_id: this.sharer,
      guest_link: null,
      chat: [],
    }
  }

  private withPlace(
    conn: RoomConn,
    frame: RoomClientFrame,
    fn: (peerId: string, place: Place) => void,
  ): void {
    const entry = this.placeOf(conn)
    const callId = 'call_id' in frame.payload ? frame.payload.call_id : null
    if (!entry || callId !== this.callId) return this.error(conn, frame, 'not_in_call')
    fn(entry[0], entry[1])
  }

  private placeOf(conn: RoomConn): [string, Place] | null {
    for (const e of this.places) if (e[1].conn === conn) return e
    return null
  }

  private broadcast(frame: RoomServerFrame, exceptPeerId?: string): void {
    for (const [peerId, place] of this.places) {
      if (peerId !== exceptPeerId && place.conn) this.send(place.conn, frame)
    }
  }

  private ack(conn: RoomConn, frame: RoomClientFrame, callId?: string): void {
    if (frame.id === undefined) return
    this.send(conn, {
      type: 'ack',
      payload: { id: frame.id, ...(callId ? { call_id: callId } : {}) },
    })
  }

  private error(conn: RoomConn, frame: RoomClientFrame, code: WsErrorCode): void {
    this.send(conn, {
      type: 'error',
      payload: {
        ...(frame.id !== undefined ? { id: frame.id } : {}),
        code,
        message: ERROR_TEXT[code],
      },
    })
  }

  private send(conn: RoomConn, frame: RoomServerFrame): void {
    this.opts.onFrame?.('out', frame)
    conn.deliver(frame)
  }

  private now(): string {
    return (this.opts.now ?? (() => new Date()))().toISOString()
  }
}

const ERROR_TEXT: Record<WsErrorCode, string> = {
  bad_request: 'Кадр не по схеме',
  unauthorized: 'Нет аутентификации',
  forbidden: 'Нет прав',
  not_found: 'Звонок не найден',
  room_full: 'В звонке уже 5 человек',
  not_in_call: 'Вы не в звонке',
  screen_busy: 'Экран уже показывает другой участник',
  busy: 'Занято',
  call_ended: 'Звонок уже закончился',
  rate_limited: 'Слишком часто',
  internal: 'Ошибка сервера',
}
