import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MockRoom, type RoomConn, type RoomIdentity, type RoomServerFrame } from './room'

interface TestConn extends RoomConn {
  frames: RoomServerFrame[]
  of<T extends RoomServerFrame['type']>(type: T): Extract<RoomServerFrame, { type: T }>[]
}

let n = 0
function conn(identity: RoomIdentity): TestConn {
  const frames: RoomServerFrame[] = []
  return {
    id: `c${++n}`,
    identity,
    frames,
    deliver: (f) => frames.push(f),
    of: <T extends RoomServerFrame['type']>(type: T) =>
      frames.filter((f): f is Extract<RoomServerFrame, { type: T }> => f.type === type),
  }
}

const user = (id: number): RoomIdentity => ({
  key: `u${id}`,
  userId: id,
  name: `U${id}`,
  isGuest: false,
})
const guest = (k: string): RoomIdentity => ({ key: k, userId: null, name: k, isGuest: true })

let pid = 0
function room() {
  return new MockRoom({ chatId: 10, peerId: () => `peer${String(++pid).padStart(14, '0')}` })
}

function join(r: MockRoom, c: TestConn, id = 'j') {
  r.handle(c, { type: 'call.join', id, payload: c.identity.isGuest ? {} : { chat_id: 10 } })
  return c.of('call.state').at(-1)!.payload
}

describe('подставная комната', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('вход: ack с call_id, call.state вошедшему, peer.joined остальным', () => {
    const r = room()
    const a = conn(user(1))
    const b = conn(user(2))
    const sa = join(r, a)
    expect(a.of('ack')[0]!.payload).toEqual({ id: 'j', call_id: sa.call_id })
    const sb = join(r, b)
    expect(sb.peers.map((p) => p.peer_id)).toEqual([sa.self_peer_id, sb.self_peer_id])
    expect(a.of('call.peer.joined')[0]!.payload.peer.peer_id).toBe(sb.self_peer_id)
    expect(b.of('call.peer.joined')).toHaveLength(0)
  })

  it('чужой чат — not_found; гость в закрытую комнату — call_ended', () => {
    const r = room()
    const a = conn(user(1))
    r.handle(a, { type: 'call.join', id: 'x', payload: { chat_id: 99 } })
    expect(a.of('error')[0]!.payload).toMatchObject({ id: 'x', code: 'not_found' })
    const g = conn(guest('g1'))
    r.handle(g, { type: 'call.join', id: 'y', payload: {} })
    expect(g.of('error')[0]!.payload.code).toBe('call_ended')
  })

  it('пять мест вместе с гостями; шестому room_full', () => {
    const r = room()
    join(r, conn(user(1)))
    for (const k of ['g1', 'g2', 'g3', 'g4']) join(r, conn(guest(k)))
    const sixth = conn(user(6))
    r.handle(sixth, { type: 'call.join', id: 'z', payload: { chat_id: 10 } })
    expect(sixth.of('error')[0]!.payload.code).toBe('room_full')
  })

  it('тот же человек со второго соединения: replaced всем, включая старое, затем joined', () => {
    const r = room()
    const a1 = conn(user(1))
    const b = conn(user(2))
    const s1 = join(r, a1)
    join(r, b)
    const a2 = conn(user(1))
    const s2 = join(r, a2)
    expect(a1.of('call.peer.left')[0]!.payload).toMatchObject({
      peer_id: s1.self_peer_id,
      reason: 'replaced',
    })
    const bl = b.of('call.peer.left')[0]!.payload
    expect(bl).toMatchObject({ peer_id: s1.self_peer_id, reason: 'replaced' })
    const bj = b.of('call.peer.joined').at(-1)!.payload.peer
    expect(bj.peer_id).toBe(s2.self_peer_id)
    expect(b.frames.indexOf(b.of('call.peer.left')[0]!)).toBeLessThan(
      b.frames.indexOf(b.of('call.peer.joined').at(-1)!),
    )
    expect(r.places.size).toBe(2)
  })

  it('обрыв: место держится 30 с (reconnecting), потом lost и снятие экрана', () => {
    const r = room()
    const a = conn(user(1))
    const b = conn(user(2))
    const sa = join(r, a)
    join(r, b)
    r.handle(a, { type: 'call.screen.start', id: 's', payload: { call_id: sa.call_id } })
    r.disconnect(a)
    expect(b.of('call.peer.updated').at(-1)!.payload.peer).toMatchObject({
      peer_id: sa.self_peer_id,
      reconnecting: true,
    })
    vi.advanceTimersByTime(29_999)
    expect(b.of('call.peer.left')).toHaveLength(0)
    vi.advanceTimersByTime(1)
    expect(b.of('call.peer.left')[0]!.payload).toMatchObject({
      peer_id: sa.self_peer_id,
      reason: 'lost',
    })
    expect(b.of('call.screen').at(-1)!.payload.peer_id).toBeNull()
  })

  it('вернулся за 30 с — повторный вход заменяет удержанное место', () => {
    const r = room()
    const a = conn(user(1))
    const b = conn(user(2))
    const sa = join(r, a)
    join(r, b)
    r.disconnect(a)
    const a2 = conn(user(1))
    const sa2 = join(r, a2)
    expect(b.of('call.peer.left')[0]!.payload).toMatchObject({
      peer_id: sa.self_peer_id,
      reason: 'replaced',
    })
    expect(sa2.peers).toHaveLength(2)
    vi.advanceTimersByTime(60_000)
    expect(b.of('call.peer.left')).toHaveLength(1) // таймер удержания снят
  })

  it('экран: один на комнату, гостю нельзя, выход показывающего снимает показ', () => {
    const r = room()
    const a = conn(user(1))
    const b = conn(user(2))
    const g = conn(guest('g'))
    const sa = join(r, a)
    join(r, b)
    join(r, g)
    r.handle(a, { type: 'call.screen.start', id: '1', payload: { call_id: sa.call_id } })
    expect(a.of('ack').at(-1)!.payload.id).toBe('1')
    expect(b.of('call.screen').at(-1)!.payload.peer_id).toBe(sa.self_peer_id)
    expect(a.of('call.screen').at(-1)!.payload.peer_id).toBe(sa.self_peer_id)
    r.handle(b, { type: 'call.screen.start', id: '2', payload: { call_id: sa.call_id } })
    expect(b.of('error').at(-1)!.payload).toMatchObject({ id: '2', code: 'screen_busy' })
    r.handle(g, { type: 'call.screen.start', id: '3', payload: { call_id: sa.call_id } })
    expect(g.of('error').at(-1)!.payload.code).toBe('forbidden')
    r.handle(a, { type: 'call.leave', id: '4', payload: { call_id: sa.call_id } })
    expect(b.of('call.screen').at(-1)!.payload.peer_id).toBeNull()
  })

  it('сигналы пересылаются адресату с from_peer_id; чужой адресат — not_in_call', () => {
    const r = room()
    const a = conn(user(1))
    const b = conn(user(2))
    const sa = join(r, a)
    const sb = join(r, b)
    const data = { type: 'offer', sdp: 'v=0' }
    r.handle(a, {
      type: 'call.signal',
      payload: { call_id: sa.call_id, to_peer_id: sb.self_peer_id, kind: 'description', data },
    })
    expect(b.of('call.signal')[0]!.payload).toEqual({
      call_id: sa.call_id,
      from_peer_id: sa.self_peer_id,
      kind: 'description',
      data,
    })
    r.handle(a, {
      type: 'call.signal',
      id: 'q',
      payload: {
        call_id: sa.call_id,
        to_peer_id: 'nobody00000000000',
        kind: 'candidate',
        data: null,
      },
    })
    expect(a.of('error').at(-1)!.payload).toMatchObject({ id: 'q', code: 'not_in_call' })
  })

  it('call.media обновляет участника для остальных', () => {
    const r = room()
    const a = conn(user(1))
    const b = conn(user(2))
    const sa = join(r, a)
    join(r, b)
    r.handle(a, {
      type: 'call.media',
      payload: { call_id: sa.call_id, muted: true, mic_available: false },
    })
    expect(b.of('call.peer.updated').at(-1)!.payload.peer).toMatchObject({
      muted: true,
      mic_available: false,
    })
  })

  it('выход последнего пользователя закрывает комнату: гостям call.ended', () => {
    const r = room()
    const a = conn(user(1))
    const g = conn(guest('g'))
    const sa = join(r, a)
    join(r, g)
    r.handle(a, { type: 'call.leave', payload: { call_id: sa.call_id } })
    expect(g.of('call.peer.left').at(-1)!.payload.reason).toBe('left')
    expect(g.of('call.ended')[0]!.payload).toMatchObject({ call_id: sa.call_id, reason: 'ended' })
    expect(r.callId).toBeNull()
  })

  it('вывод участника: peer.left {left} приходит и ему самому', () => {
    const r = room()
    const a = conn(user(1))
    const b = conn(user(2))
    join(r, a)
    const sb = join(r, b)
    r.kick(sb.self_peer_id)
    expect(b.of('call.peer.left')[0]!.payload).toMatchObject({
      peer_id: sb.self_peer_id,
      reason: 'left',
    })
    expect(a.of('call.peer.left')[0]!.payload.peer_id).toBe(sb.self_peer_id)
  })

  it('команды без входа — not_in_call', () => {
    const r = room()
    const a = conn(user(1))
    r.handle(a, {
      type: 'call.media',
      id: 'm',
      payload: { call_id: 'x', muted: false, mic_available: true },
    })
    expect(a.of('error')[0]!.payload.code).toBe('not_in_call')
  })
})
