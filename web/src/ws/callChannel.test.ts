// Проверка совместимости форм на этапе компиляции: `callChannel` должен подставляться
// в движок звонков (rtc/signaling.ts, Ф8), а `wsRealtimeSource` — в `shared/realtime`
// (Ф4) без адаптеров. Интерфейсы ниже — копии их объявлений (на момент написания).

import { describe, expect, it } from 'vitest'
import type {
  AckPayload,
  ClientCallJoin,
  ClientCallLeave,
  ClientCallMedia,
  ClientCallScreenStart,
  ClientCallScreenStop,
  ClientCallSignal,
  ClientMessage,
  ReadyPayload,
  ServerMessage,
} from '@/api/generated/ws'
import { callChannel } from './callChannel'
import { toRealtimeStatus, wsRealtimeSource } from './realtimeSource'

type CallClientFrame =
  | ClientCallJoin
  | ClientCallLeave
  | ClientCallSignal
  | ClientCallMedia
  | ClientCallScreenStart
  | ClientCallScreenStop
type Payload<T extends CallClientFrame['type']> = Extract<CallClientFrame, { type: T }>['payload']
type AnyPayloadHandler = { bivarianceHack(payload: unknown): void }['bivarianceHack']

interface SignalingChannel {
  on(
    type:
      | 'call.state'
      | 'call.peer.joined'
      | 'call.peer.updated'
      | 'call.peer.left'
      | 'call.screen'
      | 'call.signal'
      | 'call.ended',
    handler: AnyPayloadHandler,
  ): () => void
  send(frame: ClientCallSignal | ClientCallMedia): boolean
  request(type: 'call.join', payload: Payload<'call.join'>): Promise<AckPayload>
  request(type: 'call.leave', payload: Payload<'call.leave'>): Promise<AckPayload>
  request(type: 'call.screen.start', payload: Payload<'call.screen.start'>): Promise<AckPayload>
  request(type: 'call.screen.stop', payload: Payload<'call.screen.stop'>): Promise<AckPayload>
  onReady(handler: (ready: ReadyPayload, info: { recovered: boolean }) => void): () => void
  status?(): unknown
  subscribeStatus?(handler: (status: unknown) => void): () => void
}

interface RealtimeSource {
  subscribe(fn: (frame: ServerMessage, info: { recovered: boolean }) => void): () => void
  send(frame: ClientMessage): boolean
  status(): 'connecting' | 'online' | 'reconnecting'
  onStatus(fn: (s: 'connecting' | 'online' | 'reconnecting') => void): () => void
}

const asSignaling: SignalingChannel = callChannel
const asRealtime: RealtimeSource = wsRealtimeSource

describe('формы для соседей', () => {
  it('callChannel и wsRealtimeSource подходят структурно', () => {
    expect(typeof asSignaling.request).toBe('function')
    expect(typeof asRealtime.subscribe).toBe('function')
  })

  it('без соединения канал не шлёт и отвечает disconnected', async () => {
    expect(
      callChannel.send({
        type: 'call.media',
        payload: { call_id: 'c', muted: false, mic_available: true },
      }),
    ).toBe(false)
    await expect(callChannel.request('call.leave', { call_id: 'c' })).rejects.toMatchObject({
      code: 'disconnected',
    })
  })

  it('статус источника для shared/realtime: open → online, idle/connecting → connecting, прочее → reconnecting', () => {
    expect(toRealtimeStatus({ kind: 'open' })).toBe('online')
    expect(toRealtimeStatus({ kind: 'connecting' })).toBe('connecting')
    expect(toRealtimeStatus({ kind: 'reconnecting', attempt: 1, nextAt: null })).toBe(
      'reconnecting',
    )
    expect(toRealtimeStatus({ kind: 'offline' })).toBe('reconnecting')
    expect(toRealtimeStatus({ kind: 'closed', reason: 'auth' })).toBe('reconnecting')
    expect(toRealtimeStatus({ kind: 'idle' })).toBe('connecting')
  })
})
