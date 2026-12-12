// Порядок ответов на `call.join`. PROTOCOL.md описывает `ack` → `call.state`, а настоящий
// сервер шлёт `call.state` раньше `ack`. Движок должен работать при обоих порядках: каждый
// сценарий прогоняется дважды на управляемом канале (кадры и ответы — по команде теста).

import { afterEach, describe, expect, it } from 'vitest'
import type { AckPayload, CallPeer, CallState, ReadyPayload } from '@/api/generated/ws'
import { createCallEngine, type CallEngine } from './engine'
import type { MediaDevicesLike } from './media'
import type { SignalingChannel } from './signaling'

class FakeTrack {
  readyState: 'live' | 'ended' = 'live'
  enabled = true
  contentHint = ''
  constructor(readonly kind: 'audio' | 'video') {}
  stop() {
    this.readyState = 'ended'
  }
  getSettings() {
    return { deviceId: 'fake' }
  }
  addEventListener() {}
  removeEventListener() {}
}

/** Микрофон выдаётся сразу; число запросов — `mics`. */
class Devices implements MediaDevicesLike {
  mics = 0
  getUserMedia(): Promise<MediaStream> {
    this.mics++
    const track = new FakeTrack('audio')
    return Promise.resolve({
      getTracks: () => [track],
      getAudioTracks: () => [track],
      getVideoTracks: () => [],
    } as unknown as MediaStream)
  }
  getDisplayMedia(): Promise<MediaStream> {
    return Promise.reject(new Error('нет экрана'))
  }
  enumerateDevices(): Promise<MediaDeviceInfo[]> {
    return Promise.resolve([])
  }
  addEventListener() {}
  removeEventListener() {}
}

interface Pending {
  type: string
  payload: Record<string, unknown>
  resolve(ack: AckPayload): void
  reject(err: unknown): void
}

/** Канал, которым управляет тест. */
class Channel {
  open = true
  readonly requests: Pending[] = []
  private handlers = new Map<string, Set<(p: unknown) => void>>()
  private readyHandlers = new Set<(r: ReadyPayload, i: { recovered: boolean }) => void>()
  private statusHandlers = new Set<(s: string) => void>()
  private seq = 0

  on(type: string, handler: (p: unknown) => void): () => void {
    let set = this.handlers.get(type)
    if (!set) this.handlers.set(type, (set = new Set()))
    set.add(handler)
    return () => set.delete(handler)
  }
  onReady(handler: (r: ReadyPayload, i: { recovered: boolean }) => void): () => void {
    this.readyHandlers.add(handler)
    return () => this.readyHandlers.delete(handler)
  }
  send(): boolean {
    return this.open
  }
  request(type: string, payload: Record<string, unknown>): Promise<AckPayload> {
    return new Promise((resolve, reject) => {
      this.requests.push({ type, payload, resolve, reject })
    })
  }
  status(): string {
    return this.open ? 'open' : 'reconnecting'
  }
  subscribeStatus(handler: (s: string) => void): () => void {
    this.statusHandlers.add(handler)
    return () => this.statusHandlers.delete(handler)
  }

  emit(type: string, payload: unknown): void {
    for (const h of [...(this.handlers.get(type) ?? [])]) h(payload)
  }
  drop(): void {
    this.open = false
    for (const h of this.statusHandlers) h('reconnecting')
  }
  ready(calls: string[], recovered: boolean): void {
    this.open = true
    for (const h of this.statusHandlers) h('open')
    const ready: ReadyPayload = {
      user_id: 1,
      peer: null,
      server_time: new Date().toISOString(),
      calls: calls.map((id) => ({ call_id: id, chat_id: 10, kind: 'group', state: 'active' })),
      ringing: [],
    } as unknown as ReadyPayload
    for (const h of [...this.readyHandlers]) h(ready, { recovered })
  }
  all(type: string): Pending[] {
    return this.requests.filter((r) => r.type === type)
  }
  last(type: string): Pending {
    const r = this.all(type).at(-1)
    if (!r) throw new Error(`нет команды ${type}`)
    return r
  }
  ack(r: Pending, callId?: string): void {
    r.resolve({ id: `a${++this.seq}`, ...(callId ? { call_id: callId } : {}) })
  }
}

function peer(peerId: string): CallPeer {
  return {
    peer_id: peerId,
    user_id: 1,
    is_guest: false,
    name: 'Анна',
    muted: false,
    mic_available: true,
    reconnecting: false,
    joined_at: new Date().toISOString(),
  }
}

function state(callId: string, chatId: number, selfPeerId: string): CallState {
  return {
    call_id: callId,
    chat_id: chatId,
    kind: chatId === 7 ? 'direct' : 'group',
    state: 'active',
    title: null,
    started_at: new Date().toISOString(),
    capacity: 5,
    self_peer_id: selfPeerId,
    peers: [peer(selfPeerId)],
    screen_peer_id: null,
    guest_link: null,
    chat: [],
  }
}

const settle = () => new Promise((r) => setTimeout(r, 5))

type Order = 'call.state → ack' | 'ack → call.state'
const ORDERS: Order[] = ['call.state → ack', 'ack → call.state']

const engines: CallEngine[] = []
afterEach(() => {
  for (const e of engines.splice(0)) e.dispose()
})

function setup() {
  const channel = new Channel()
  const devices = new Devices()
  const engine = createCallEngine({
    signaling: channel as unknown as SignalingChannel,
    mediaDevices: devices,
    getIceServers: () => Promise.resolve({ ice_servers: [], ttl: 3600 }),
  })
  engines.push(engine)
  channel.ready([], false)
  return { channel, devices, engine }
}

for (const order of ORDERS) {
  /** Ответ сервера на последний call.join в заданном порядке. */
  async function answerJoin(channel: Channel, st: CallState): Promise<void> {
    const req = channel.last('call.join')
    if (order === 'call.state → ack') {
      channel.emit('call.state', st)
      channel.ack(req, st.call_id)
    } else {
      channel.ack(req, st.call_id)
      await settle()
      channel.emit('call.state', st)
    }
    await settle()
  }

  /** Вошли в звонок и вышли из него — история входов в той же WS-сессии. */
  async function joinAndLeave(s: ReturnType<typeof setup>): Promise<void> {
    void s.engine.join({ chatId: 10 })
    await settle()
    await answerJoin(s.channel, state('g1', 10, 'p1'))
    expect(s.engine.store.getState().phase).toBe('active')
    const leaving = s.engine.leave()
    s.channel.ack(s.channel.last('call.leave'))
    await leaving
    expect(s.engine.store.getState().phase).toBe('ended')
  }

  const leavesFor = (channel: Channel, callId: string) =>
    channel.all('call.leave').filter((r) => r.payload.call_id === callId)

  describe(`порядок ответов на call.join: ${order}`, () => {
    it('первый вход: active', async () => {
      const { channel, engine } = setup()
      void engine.join({ chatId: 10 })
      await settle()
      expect(engine.store.getState().phase).toBe('joining')
      await answerJoin(channel, state('g1', 10, 'p1'))
      expect(engine.store.getState()).toMatchObject({
        phase: 'active',
        callId: 'g1',
        selfPeerId: 'p1',
      })
      expect(channel.all('call.leave')).toHaveLength(0)
    })

    it('повторный вход после обрыва: active с новым местом', async () => {
      const { channel, engine } = setup()
      void engine.join({ chatId: 10 })
      await settle()
      await answerJoin(channel, state('g1', 10, 'p1'))
      channel.drop()
      expect(engine.store.getState().phase).toBe('reconnecting')
      channel.ready(['g1'], true)
      await settle()
      expect(channel.all('call.join')).toHaveLength(2)
      await answerJoin(channel, state('g1', 10, 'p2'))
      expect(engine.store.getState()).toMatchObject({ phase: 'active', selfPeerId: 'p2' })
      expect(channel.all('call.leave')).toHaveLength(0)
    })

    it('второй вход в той же сессии, тот же чат: active, не зависает в joining', async () => {
      const s = setup()
      await joinAndLeave(s)
      void s.engine.join({ chatId: 10 })
      await settle()
      await answerJoin(s.channel, state('g2', 10, 'p2'))
      expect(s.engine.store.getState()).toMatchObject({ phase: 'active', callId: 'g2' })
      expect(leavesFor(s.channel, 'g2')).toHaveLength(0)
    })

    it('второй вход в той же сессии, другой чат: active, call.leave не уходит', async () => {
      const s = setup()
      await joinAndLeave(s)
      void s.engine.join({ chatId: 20 })
      await settle()
      await answerJoin(s.channel, state('g3', 20, 'p3'))
      expect(s.engine.store.getState()).toMatchObject({ phase: 'active', callId: 'g3' })
      expect(leavesFor(s.channel, 'g3')).toHaveLength(0)
    })

    it('принятие личного вызова после прежнего звонка: подхватывается', async () => {
      const s = setup()
      await joinAndLeave(s)
      const micsBefore = s.devices.mics
      // call.accept шлёт адаптер (Ф11) мимо движка — движку приходит только call.state.
      s.channel.emit('call.state', state('d1', 7, 'p4'))
      await settle()
      expect(s.engine.store.getState()).toMatchObject({ phase: 'active', callId: 'd1' })
      expect(leavesFor(s.channel, 'd1')).toHaveLength(0)
      expect(s.devices.mics).toBe(micsBefore + 1)
    })

    it('выход до ответа: звонок не подхватывается, место освобождается', async () => {
      const { channel, engine, devices } = setup()
      void engine.join({ chatId: 10 })
      await settle()
      const micsBefore = devices.mics
      await engine.leave()
      expect(engine.store.getState().phase).toBe('ended')
      await answerJoin(channel, state('g1', 10, 'p1'))
      expect(engine.store.getState()).toMatchObject({ phase: 'ended', callId: null })
      expect(devices.mics).toBe(micsBefore)
      expect(leavesFor(channel, 'g1')).toHaveLength(1)
    })

    it('выход до ответа и сразу новый вход: active, старое место не держим', async () => {
      const { channel, engine } = setup()
      void engine.join({ chatId: 10 })
      await settle()
      const first = channel.last('call.join')
      await engine.leave()
      void engine.join({ chatId: 10 })
      await settle()
      const second = channel.last('call.join')
      expect(second).not.toBe(first)
      // Ответы по порядку команд: сначала на первый вход, затем на второй.
      const st1 = state('g1', 10, 'p1')
      const st2 = state('g1', 10, 'p2')
      if (order === 'call.state → ack') {
        channel.emit('call.state', st1)
        channel.ack(first, 'g1')
        channel.emit('call.state', st2)
        channel.ack(second, 'g1')
      } else {
        channel.ack(first, 'g1')
        await settle()
        channel.emit('call.state', st1)
        channel.ack(second, 'g1')
        await settle()
        channel.emit('call.state', st2)
      }
      await settle()
      expect(engine.store.getState()).toMatchObject({ phase: 'active', selfPeerId: 'p2' })
      // Тот же звонок: call.leave по общему call_id освободил бы и новое место.
      expect(leavesFor(channel, 'g1')).toHaveLength(0)
    })
  })
}

describe('call.join без ack (таймаут)', () => {
  it('call.state пришёл, а ack потерялся: остаёмся в звонке', async () => {
    const { channel, engine } = setup()
    void engine.join({ chatId: 10 })
    await settle()
    channel.emit('call.state', state('g1', 10, 'p1'))
    channel.last('call.join').reject(new Error('таймаут'))
    await settle()
    expect(engine.store.getState()).toMatchObject({ phase: 'active', callId: 'g1', error: null })
    expect(channel.all('call.leave')).toHaveLength(0)
  })

  it('таймаут, затем поздний call.state: не принимается, место освобождается', async () => {
    const { channel, engine, devices } = setup()
    void engine.join({ chatId: 10 })
    await settle()
    channel.last('call.join').reject(new Error('таймаут'))
    await settle()
    expect(engine.store.getState().phase).toBe('failed')
    channel.emit('call.state', state('g1', 10, 'p1'))
    await settle()
    expect(engine.store.getState()).toMatchObject({ phase: 'failed', selfPeerId: null })
    expect(channel.last('call.leave').payload).toEqual({ call_id: 'g1' })
    expect(devices.mics).toBe(1)
  })
})
