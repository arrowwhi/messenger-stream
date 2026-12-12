// Движок целиком на подставной комнате: вход/выход и повторный вход после обрыва канала.
// Узел без браузера: медиа — подделки, RTCPeerConnection не создаётся (в звонке один участник
// или собеседник — «голое» соединение комнаты без движка, а соединение — заглушка).

import { afterEach, describe, expect, it } from 'vitest'
import { type CallEngine, type CallEngineEvent, createCallEngine } from './engine'
import type { MediaDevicesLike } from './media'
import { connectToRoom } from './dev/memory'
import {
  MockRoom,
  type RoomClientFrame,
  type RoomConn,
  type RoomIdentity,
  type RoomServerFrame,
} from './dev/room'

class FakeTrack {
  readyState: 'live' | 'ended' = 'live'
  enabled = true
  contentHint = ''
  stops = 0
  private listeners = new Set<() => void>()
  constructor(readonly kind: 'audio' | 'video') {}
  stop() {
    this.stops++
    this.readyState = 'ended'
  }
  getSettings() {
    return { deviceId: 'fake' }
  }
  addEventListener(_: string, fn: () => void) {
    this.listeners.add(fn)
  }
  removeEventListener(_: string, fn: () => void) {
    this.listeners.delete(fn)
  }
}

function fakeStream(kind: 'audio' | 'video') {
  const track = new FakeTrack(kind)
  const stream = {
    getTracks: () => [track],
    getAudioTracks: () => (kind === 'audio' ? [track] : []),
    getVideoTracks: () => (kind === 'video' ? [track] : []),
  }
  return { track, stream: stream as unknown as MediaStream }
}

interface Deferred<T> {
  promise: Promise<T>
  resolve(v: T): void
}
function deferred<T>(): Deferred<T> {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}

/** Устройства, у которых getUserMedia отвечает, когда скажет тест. */
class FakeDevices implements MediaDevicesLike {
  mics: { track: FakeTrack; answer: Deferred<MediaStream> }[] = []
  screens: FakeTrack[] = []
  getUserMedia(): Promise<MediaStream> {
    const { track, stream } = fakeStream('audio')
    const answer = deferred<MediaStream>()
    this.mics.push({ track, answer })
    void Promise.resolve().then(() => this.autoAnswer && answer.resolve(stream))
    // Ответ отдаём, только когда тест разрешит (или сразу при autoAnswer).
    return answer.promise.then(() => stream)
  }
  autoAnswer = true
  answerMic(i = this.mics.length - 1) {
    const m = this.mics[i]!
    m.answer.resolve(null as unknown as MediaStream)
  }
  getDisplayMedia(): Promise<MediaStream> {
    const { track, stream } = fakeStream('video')
    this.screens.push(track)
    return Promise.resolve(stream)
  }
  enumerateDevices(): Promise<MediaDeviceInfo[]> {
    return Promise.resolve([])
  }
  addEventListener() {}
  removeEventListener() {}
}

/** RTCPeerConnection-заглушка: принимает всё, ничего не соединяет. */
function fakePeerConnection(): RTCPeerConnection {
  const transceivers: unknown[] = []
  const pc = {
    signalingState: 'stable',
    connectionState: 'new',
    iceConnectionState: 'new',
    localDescription: null as RTCSessionDescriptionInit | null,
    remoteDescription: null,
    currentRemoteDescription: null,
    addTransceiver(trackOrKind: string | { kind: string }) {
      const kind = typeof trackOrKind === 'string' ? trackOrKind : trackOrKind.kind
      const t = {
        mid: null,
        direction: 'sendrecv',
        currentDirection: null,
        receiver: {
          track: { kind },
          getSynchronizationSources: () => [],
          getStats: () => Promise.resolve(new Map()),
        },
        sender: {
          track: null,
          replaceTrack: () => Promise.resolve(),
          getParameters: () => ({ encodings: [{}] }),
          setParameters: () => Promise.resolve(),
          getStats: () => Promise.resolve(new Map()),
        },
      }
      transceivers.push(t)
      return t
    },
    getTransceivers: () => transceivers,
    setLocalDescription() {
      pc.localDescription = { type: 'offer', sdp: 'v=0\r\no=- 1 2 IN IP4 0.0.0.0\r\n' }
      return Promise.resolve()
    },
    setRemoteDescription: () => Promise.resolve(),
    addIceCandidate: () => Promise.resolve(),
    getStats: () => Promise.resolve(new Map()),
    getConfiguration: () => ({}),
    setConfiguration() {},
    restartIce() {},
    close() {},
  }
  return pc as unknown as RTCPeerConnection
}

const user = (id: number): RoomIdentity => ({
  key: `u${id}`,
  userId: id,
  name: `U${id}`,
  isGuest: false,
})

let pid = 0
const engines: CallEngine[] = []

function setup(
  createPeerConnection: (cfg: RTCConfiguration) => RTCPeerConnection = fakePeerConnection,
) {
  const room = new MockRoom({ chatId: 10, peerId: () => `peer${String(++pid).padStart(14, '0')}` })
  const channel = connectToRoom(room, user(1))
  channel.latencyMs = 1
  channel.connect()
  const devices = new FakeDevices()
  const events: CallEngineEvent[] = []
  const engine = createCallEngine({
    signaling: channel,
    mediaDevices: devices,
    getIceServers: () => Promise.resolve({ ice_servers: [], ttl: 3600 }),
    createPeerConnection,
  })
  engine.onEvent((e) => events.push(e))
  engines.push(engine)
  return { room, channel, devices, engine, events }
}

/** Участник комнаты без движка — кадры просто копятся. */
function rawConn(id: number) {
  const frames: RoomServerFrame[] = []
  const conn: RoomConn = { id: `raw${id}`, identity: user(id), deliver: (f) => frames.push(f) }
  return { conn, frames }
}

async function until(cond: () => boolean, ms = 2000): Promise<void> {
  const start = Date.now()
  while (!cond()) {
    if (Date.now() - start > ms) throw new Error('не дождались')
    await new Promise((r) => setTimeout(r, 2))
  }
}
const settle = (ms = 40) => new Promise((r) => setTimeout(r, ms))

afterEach(() => {
  for (const e of engines.splice(0)) e.dispose()
})

describe('выход во время входа', () => {
  it('в фазе preparing: call.join не уходит, поток микрофона останавливается', async () => {
    const { room, devices, engine, channel } = setup()
    devices.autoAnswer = false
    const joined = engine.join({ chatId: 10 })
    expect(engine.store.getState().phase).toBe('preparing')
    const sentBefore = channel.sent
    await engine.leave()
    expect(engine.store.getState().phase).toBe('ended')
    devices.answerMic()
    await joined
    await settle()
    expect(channel.sent).toBe(sentBefore) // ни call.join, ни call.leave
    expect(room.peers()).toHaveLength(0)
    expect(devices.mics[0]!.track.stops).toBe(1)
    expect(engine.store.getState().phase).toBe('ended')
    expect(engine.store.getState().mic.stream).toBeNull()
  })

  it('в фазе joining: место освобождается по ack.call_id, call.state не подхватывается', async () => {
    const { room, devices, engine, channel } = setup()
    channel.latencyMs = 20
    const joined = engine.join({ chatId: 10 })
    await until(() => engine.store.getState().phase === 'joining')
    const micCalls = devices.mics.length
    await engine.leave() // call_id ещё нет: ack в пути
    expect(engine.store.getState().phase).toBe('ended')
    await joined
    await until(() => room.peers().length === 0)
    await settle(80)
    expect(room.peers()).toHaveLength(0)
    expect(engine.store.getState().phase).toBe('ended')
    expect(engine.store.getState().callId).toBeNull()
    // Микрофон без жеста не запрашивался, а взятый при входе остановлен.
    expect(devices.mics.length).toBe(micCalls)
    expect(devices.mics.every((m) => m.track.stops > 0)).toBe(true)
  })

  it('после выхода из ended можно войти снова (rejoin)', async () => {
    const { room, engine } = setup()
    await engine.join({ chatId: 10 })
    await until(() => engine.store.getState().phase === 'active')
    await engine.leave()
    await until(() => room.peers().length === 0)
    await engine.rejoin()
    await until(() => engine.store.getState().phase === 'active')
    expect(room.peers()).toHaveLength(1)
  })

  it('выйти и сразу войти, пока первый call.join без ответа: итог active, место одно', async () => {
    const { room, engine, channel, events } = setup()
    channel.latencyMs = 20
    void engine.join({ chatId: 10 })
    await until(() => engine.store.getState().phase === 'joining')
    await engine.leave()
    await engine.join({ chatId: 10 })
    await until(() => engine.store.getState().phase === 'active')
    await settle(150)
    const st = engine.store.getState()
    expect(st.phase).toBe('active')
    expect(st.endReason).toBeNull()
    expect(room.peers()).toHaveLength(1)
    expect(room.peers()[0]!.peer_id).toBe(st.selfPeerId)
    expect(events.filter((e) => e.type === 'error')).toEqual([])
  })

  it('выйти и войти во время запроса микрофона: итог active, первый поток остановлен', async () => {
    const { room, engine, devices } = setup()
    devices.autoAnswer = false
    const first = engine.join({ chatId: 10 })
    await engine.leave()
    const second = engine.join({ chatId: 10 })
    expect(devices.mics).toHaveLength(2)
    devices.answerMic(0)
    devices.answerMic(1)
    await Promise.all([first, second])
    await until(() => engine.store.getState().phase === 'active')
    await settle(60)
    expect(room.peers()).toHaveLength(1)
    expect(room.peers()[0]!.peer_id).toBe(engine.store.getState().selfPeerId)
    expect(devices.mics[0]!.track.stops).toBe(1)
    expect(devices.mics[1]!.track.readyState).toBe('live')
  })

  it('вход вне движка (Ф11) сразу после выхода подхватывается', async () => {
    const { room, engine, channel } = setup()
    await engine.join({ chatId: 10 })
    await until(() => engine.store.getState().phase === 'active')
    await engine.leave()
    await until(() => room.peers().length === 0)
    await channel.request('call.join', { chat_id: 10 })
    await until(() => engine.store.getState().phase === 'active')
    expect(room.peers()).toHaveLength(1)
    expect(room.peers()[0]!.peer_id).toBe(engine.store.getState().selfPeerId)
  })
})

describe('call.join, отклонённый без кода, а сервером выполненный', () => {
  /** Первый call.join «теряется»: уходит на сервер, но запрос отклоняется как по таймауту. */
  function loseFirstJoin(channel: ReturnType<typeof setup>['channel']) {
    const request = channel.request.bind(channel)
    let lost = false
    channel.request = ((type: Parameters<typeof request>[0], payload: never) => {
      const p = request(type, payload)
      if (type !== 'call.join' || lost) return p
      lost = true
      p.catch(() => {})
      return Promise.reject(new Error('таймаут'))
    }) as typeof channel.request
  }

  it('первый вход в failed: запоздалый call.state не принимается, место освобождается', async () => {
    const { room, engine, channel, devices } = setup()
    loseFirstJoin(channel)
    await engine.join({ chatId: 10 })
    expect(engine.store.getState().phase).toBe('failed')
    await settle(60)
    expect(engine.store.getState().phase).toBe('failed')
    expect(engine.store.getState().selfPeerId).toBeNull()
    await until(() => room.peers().length === 0)
    expect(devices.mics).toHaveLength(1)
  })

  it('после выхода из failed: не подхватывается как вход Ф11, микрофон не запрашивается', async () => {
    const { room, engine, channel, devices } = setup()
    channel.latencyMs = 20
    loseFirstJoin(channel)
    await engine.join({ chatId: 10 })
    expect(engine.store.getState().phase).toBe('failed')
    await engine.leave()
    await settle(100)
    expect(engine.store.getState().phase).toBe('ended')
    expect(room.peers()).toHaveLength(0)
    expect(devices.mics).toHaveLength(1)
    expect(devices.mics[0]!.track.readyState).toBe('ended')
  })

  it('call.state звонка в другом чате — вход мимо движка: подхватывается, call.leave не уходит', async () => {
    const { room, engine, channel, devices } = setup()
    loseFirstJoin(channel)
    const leaves: string[] = []
    const handle = room.handle.bind(room)
    room.handle = (conn, frame) => {
      if (frame.type === 'call.leave') leaves.push(frame.payload.call_id)
      handle(conn, frame)
    }
    await engine.join({ chatId: 10 })
    expect(engine.store.getState().phase).toBe('failed')
    await settle(30) // запоздалый call.state чата 10 отброшен, место там освобождено
    expect(room.peers()).toHaveLength(0)
    const leavesBefore = leaves.length

    // Личный вызов в чате 20 (Ф11) — его call.state приходит в тот же канал.
    const other = new MockRoom({
      chatId: 20,
      peerId: () => `peer${String(++pid).padStart(14, '0')}`,
    })
    const conn: RoomConn = { id: 'b', identity: user(1), deliver: (f) => channel.receive(f) }
    other.handle(conn, { type: 'call.join', payload: { chat_id: 20 } })
    await until(() => engine.store.getState().phase === 'active')
    await settle(30)
    const st = engine.store.getState()
    expect(st.callId).toBe(other.summaries()[0]!.call_id)
    expect(st.selfPeerId).toBe(other.peers()[0]!.peer_id)
    expect(leaves.length).toBe(leavesBefore)
    expect(other.peers()).toHaveLength(1)
    expect(devices.mics).toHaveLength(2) // подхват берёт микрофон заново, как при любом входе Ф11
  })

  it('вне окна ожидания call.state считается входом Ф11', async () => {
    const { room, engine, channel } = setup()
    channel.latencyMs = 20
    loseFirstJoin(channel)
    const realNow = Date.now
    try {
      await engine.join({ chatId: 10 })
      await engine.leave()
      await settle(100) // ответ на потерянный вход пришёл и место освобождено
      expect(room.peers()).toHaveLength(0)
      // Запись о потерянном входе ещё не использована бы — но окно истекло.
      Date.now = () => realNow() + 11_000
      await channel.request('call.join', { chat_id: 10 })
      await until(() => engine.store.getState().phase === 'active')
      expect(room.peers()).toHaveLength(1)
    } finally {
      Date.now = realNow
    }
  })
})

describe('показ экрана при повторном входе', () => {
  async function sharing() {
    const s = setup()
    await s.engine.join({ chatId: 10 })
    await until(() => s.engine.store.getState().phase === 'active')
    await s.engine.startScreenShare()
    const self = s.engine.store.getState().selfPeerId
    await until(() => s.engine.store.getState().screen.sharerPeerId === self)
    return s
  }

  it('обрыв канала: захват жив, call.screen.start повторяется с новым peer_id', async () => {
    const { room, channel, devices, engine, events } = await sharing()
    const oldSelf = engine.store.getState().selfPeerId
    channel.drop()
    await settle(10)
    channel.connect()
    await until(() => {
      const st = engine.store.getState()
      return st.phase === 'active' && st.selfPeerId !== oldSelf
    })
    const self = engine.store.getState().selfPeerId
    await until(() => engine.store.getState().screen.sharerPeerId === self)
    expect(room.sharer).toBe(self)
    expect(devices.screens[0]!.stops).toBe(0)
    expect(devices.screens[0]!.readyState).toBe('live')
    expect(engine.store.getState().screen.stream).not.toBeNull()
    expect(events.filter((e) => e.type === 'screen_busy' || e.type === 'error')).toEqual([])
  })

  it('другой успел занять показ до нашего повтора: гасим захват и сообщаем screen_busy', async () => {
    const { room, channel, devices, engine, events } = await sharing()
    const other = rawConn(2)
    room.handle(other.conn, { type: 'call.join', id: 'j', payload: { chat_id: 10 } })
    await settle()
    // Гонка: между нашим повторным входом (сервер снял наш показ) и повтором call.screen.start
    // показ начинает другой участник.
    const handle = room.handle.bind(room)
    room.handle = (conn, frame) => {
      if (frame.type === 'call.screen.start' && conn !== other.conn) {
        handle(other.conn, { type: 'call.screen.start', id: 's', payload: frame.payload })
      }
      handle(conn, frame)
    }
    channel.drop()
    await settle(10)
    channel.connect()
    await until(() => events.some((e) => e.type === 'screen_busy'))
    expect(devices.screens[0]!.stops).toBeGreaterThan(0)
    const otherId = other.frames.find((f) => f.type === 'call.state')!.payload
    await until(() => engine.store.getState().screen.sharerPeerId !== null)
    const st = engine.store.getState()
    expect(st.phase).toBe('active')
    expect(st.screen.sharerPeerId).not.toBe(st.selfPeerId)
    expect(room.sharer).toBe('self_peer_id' in otherId ? otherId.self_peer_id : null)
    expect(events.some((e) => e.type === 'error')).toBe(false)
  })

  it('пользователь остановил показ, пока повторный call.screen.start ждёт ответа', async () => {
    const { room, channel, engine } = await sharing()
    const handle = room.handle.bind(room)
    let held: (() => void) | null = null
    room.handle = (conn, frame) => {
      if (frame.type === 'call.screen.start') held = () => handle(conn, frame)
      else handle(conn, frame)
    }
    channel.drop()
    await settle(10)
    channel.connect()
    await until(() => held !== null)
    engine.stopScreenShare()
    room.handle = handle
    held!()
    await settle(60)
    expect((engine as unknown as { screenResuming: boolean }).screenResuming).toBe(false)
    expect(engine.store.getState().screen.stream).toBeNull()
  })
})

describe('call.signal: id и повтор после rate_limited (PROTOCOL §6)', () => {
  /** Собеседник уже в звонке; первые `rejects` сигналов движка сервер отклоняет. */
  async function withPeer(rejects: number) {
    const pcs: RTCPeerConnection[] = []
    const s = setup(() => {
      const pc = fakePeerConnection()
      pcs.push(pc)
      return pc
    })
    const other = rawConn(2)
    s.room.handle(other.conn, { type: 'call.join', id: 'j', payload: { chat_id: 10 } })
    const signals: RoomClientFrame[] = []
    let left = rejects
    const handle = s.room.handle.bind(s.room)
    s.room.handle = (conn, frame) => {
      if (frame.type === 'call.signal' && conn !== other.conn) {
        signals.push(frame)
        if (left > 0) {
          left--
          conn.deliver({
            type: 'error',
            payload: { id: frame.id!, code: 'rate_limited', message: 'Слишком часто' },
          })
          return
        }
      }
      handle(conn, frame)
    }
    await s.engine.join({ chatId: 10 })
    await until(() => s.engine.store.getState().phase === 'active')
    // Подделка соединения сама negotiationneeded не шлёт — запускаем offer вручную.
    await until(() => pcs.length > 0)
    pcs[0]!.onnegotiationneeded?.(new Event('negotiationneeded'))
    return { ...s, other, signals }
  }

  const delivered = (frames: RoomServerFrame[]) => frames.filter((f) => f.type === 'call.signal')

  it('сигнал уходит с id; отклонённый повторяется тем же kind/data и доходит', async () => {
    const { engine, other, signals } = await withPeer(1)
    await until(() => delivered(other.frames).length > 0)
    expect(signals.length).toBeGreaterThanOrEqual(2)
    expect(signals.every((f) => typeof f.id === 'string' && f.id !== '')).toBe(true)
    expect(signals[1]!.id).not.toBe(signals[0]!.id) // повтор — новая команда
    expect(signals[1]!.payload).toEqual(signals[0]!.payload)
    expect(delivered(other.frames)[0]!.payload).toMatchObject({
      kind: 'description',
      data: (signals[0]!.payload as { data: unknown }).data,
    })
    expect(engine.debug.counters.signalRetries).toBe(1)
    expect(engine.debug.counters.signalsUnsent).toBe(0)
  })

  it('выход из звонка сбрасывает очередь: повторов после leave нет', async () => {
    const { engine, signals } = await withPeer(100)
    await until(() => signals.length >= 1)
    await engine.leave()
    const count = signals.length
    await settle(400) // дольше первых пауз повтора
    expect(signals.length).toBe(count)
  })
})
