// Подделки для тестов адаптера: устройства, RTCPeerConnection, управляемый канал `call.*`.
// Только для тестов (vitest); в сборку не попадает — его никто не импортирует из кода.

import type {
  AckPayload,
  CallPeer,
  CallRingPayload,
  CallState,
  ReadyPayload,
} from '@/api/generated/ws'
import type { MediaDevicesLike, SignalingChannel } from '@/rtc'
import type { CallControllerChannel } from './createCallController'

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

function fakeStream(kind: 'audio' | 'video'): MediaStream {
  const track = new FakeTrack(kind)
  return {
    getTracks: () => [track],
    getAudioTracks: () => (kind === 'audio' ? [track] : []),
    getVideoTracks: () => (kind === 'video' ? [track] : []),
  } as unknown as MediaStream
}

/** Устройства: микрофон и экран выдаются сразу. */
export const fakeDevices: MediaDevicesLike = {
  getUserMedia: () => Promise.resolve(fakeStream('audio')),
  getDisplayMedia: () => Promise.resolve(fakeStream('video')),
  enumerateDevices: () => Promise.resolve([]),
  addEventListener() {},
  removeEventListener() {},
}

/** RTCPeerConnection-заглушка: принимает всё, ничего не соединяет. */
export function fakePeerConnection(): RTCPeerConnection {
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
    addEventListener() {},
    removeEventListener() {},
  }
  return pc as unknown as RTCPeerConnection
}

interface PendingRequest {
  type: string
  payload: Record<string, unknown>
  resolve(ack: AckPayload): void
  reject(err: unknown): void
}

type AnyHandler = (payload: unknown) => void

/**
 * Канал, которым управляет тест: кадры сервера — emit(), ответы на команды — через
 * requests (resolve/reject). Подходит и движку (SignalingChannel), и адаптеру.
 */
export class FakeChannel {
  open = true
  readonly requests: PendingRequest[] = []
  readonly sent: unknown[] = []
  private handlers = new Map<string, Set<AnyHandler>>()
  private readyHandlers = new Set<(r: ReadyPayload, i: { recovered: boolean }) => void>()
  private statusHandlers = new Set<(s: string) => void>()
  private ackSeq = 0

  on(type: string, handler: AnyHandler): () => void {
    let set = this.handlers.get(type)
    if (!set) this.handlers.set(type, (set = new Set()))
    set.add(handler)
    return () => set.delete(handler)
  }

  onReady(handler: (r: ReadyPayload, i: { recovered: boolean }) => void): () => void {
    this.readyHandlers.add(handler)
    return () => this.readyHandlers.delete(handler)
  }

  send(frame: unknown): boolean {
    this.sent.push(frame)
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

  // ——— управление из теста ———

  emit(type: string, payload: unknown): void {
    for (const h of [...(this.handlers.get(type) ?? [])]) h(payload)
  }

  ready(over: Partial<ReadyPayload> = {}, recovered = false): void {
    this.open = true
    for (const h of this.statusHandlers) h('open')
    const ready: ReadyPayload = {
      user_id: 1,
      peer: null,
      server_time: new Date().toISOString(),
      calls: [],
      ringing: [],
      ...over,
    }
    for (const h of [...this.readyHandlers]) h(ready, { recovered })
  }

  drop(): void {
    this.open = false
    for (const h of this.statusHandlers) h('reconnecting')
  }

  /** Последняя команда этого типа. */
  last(type: string): PendingRequest | undefined {
    return this.requests.filter((r) => r.type === type).at(-1)
  }

  ack(type: string, callId?: string): void {
    const r = this.last(type)
    if (!r) throw new Error(`нет команды ${type}`)
    r.resolve({ id: `a${++this.ackSeq}`, ...(callId ? { call_id: callId } : {}) })
  }

  asAdapterChannel(): CallControllerChannel {
    return this as unknown as CallControllerChannel
  }

  asSignaling(): SignalingChannel {
    return this as unknown as SignalingChannel
  }
}

export function peer(peerId: string, userId: number | null, name: string): CallPeer {
  return {
    peer_id: peerId,
    user_id: userId,
    is_guest: userId === null,
    name,
    muted: false,
    mic_available: true,
    reconnecting: false,
    joined_at: new Date().toISOString(),
  }
}

export function callState(over: Partial<CallState> = {}): CallState {
  return {
    call_id: 'c1',
    chat_id: 7,
    kind: 'direct',
    state: 'ringing',
    title: null,
    started_at: new Date().toISOString(),
    capacity: 5,
    self_peer_id: 'pA',
    peers: [peer('pA', 1, 'Анна')],
    screen_peer_id: null,
    guest_link: null,
    chat: [],
    ...over,
  }
}

export function ring(callId: string, chatId: number, inMs = 45_000): CallRingPayload {
  return {
    call_id: callId,
    chat_id: chatId,
    from: { id: 2, login: 'oleg', name: 'Олег Ким' },
    expires_at: new Date(Date.now() + inMs).toISOString(),
  }
}

export async function until(cond: () => boolean, ms = 2000): Promise<void> {
  const start = Date.now()
  while (!cond()) {
    if (Date.now() - start > ms) throw new Error('не дождались')
    await new Promise((r) => setTimeout(r, 2))
  }
}

export const settle = (ms = 30) => new Promise((r) => setTimeout(r, ms))
