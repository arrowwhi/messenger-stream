import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AckPayload, ClientMessage, ReadyPayload, ServerMessage } from '@/api/generated/ws'
import { DevSignalingChannel } from './dev/clientChannel'
import { connectToRoom } from './dev/memory'
import { MockRoom } from './dev/room'
import { type SignalingChannel, isOpenStatus } from './signaling'

// Форма `callChannel` Ф2 по заметке стыков (сам `@/ws` движок не импортирует). Проверка
// на уровне типов: такой объект подставляется в движок без адаптера.
type ServerType = ServerMessage['type']
type ClientType = ClientMessage['type']
type PayloadOf<T extends ServerType> = Extract<ServerMessage, { type: T }>['payload']
type ClientPayloadOf<T extends ClientType> = Extract<ClientMessage, { type: T }>['payload']
type WsStatus =
  | { kind: 'idle' | 'connecting' | 'open' | 'offline' }
  | { kind: 'reconnecting'; attempt: number; nextAt: number }
  | { kind: 'closed'; reason: string }
interface F2CallChannel {
  on<T extends ServerType>(type: T, h: (p: PayloadOf<T>) => void): () => void
  onReady(h: (ready: ReadyPayload, info: { recovered: boolean }) => void): () => void
  send(frame: ClientMessage): boolean
  request<T extends ClientType>(
    type: T,
    payload: ClientPayloadOf<T>,
    opts?: { timeoutMs?: number },
  ): Promise<AckPayload>
  status(): WsStatus
  subscribeStatus(h: (s: WsStatus) => void): () => void
}
// Если форма разойдётся, сломается typecheck (во время выполнения проверять нечего).
type Assert<T extends true> = T
export type F2FitsEngine = Assert<F2CallChannel extends SignalingChannel ? true : false>

describe('сигнальный канал', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('статус «открыто» распознаётся по строке и по полю объекта', () => {
    expect(isOpenStatus('open')).toBe(true)
    expect(isOpenStatus({ kind: 'open' })).toBe(true)
    expect(isOpenStatus({ state: 'open' })).toBe(true)
    expect(isOpenStatus({ kind: 'reconnecting', attempt: 1 })).toBe(false)
    expect(isOpenStatus('reconnecting')).toBe(false)
    expect(isOpenStatus(null)).toBe(false)
  })

  it('подставной канал: send без соединения — false, ready несёт calls, ошибка — { code }', async () => {
    const room = new MockRoom({ chatId: 10 })
    const ch: DevSignalingChannel = connectToRoom(room, {
      key: 'u1',
      userId: 1,
      name: 'A',
      isGuest: false,
    })
    expect(
      ch.send({ type: 'call.media', payload: { call_id: 'x', muted: false, mic_available: true } }),
    ).toBe(false)
    const readies: { calls: number; recovered: boolean }[] = []
    ch.onReady((r, i) => readies.push({ calls: r.calls.length, recovered: i.recovered }))
    const statuses: string[] = []
    ch.subscribeStatus((s) => statuses.push(s))
    ch.connect()
    await vi.advanceTimersByTimeAsync(20)
    expect(readies).toEqual([{ calls: 0, recovered: false }])
    const join = ch.request('call.join', { chat_id: 10 })
    await vi.advanceTimersByTimeAsync(40)
    const ack = await join
    expect(ack.call_id).toBe(room.callId)
    const bad = ch.request('call.join', { chat_id: 99 })
    const caught = bad.catch((e: unknown) => e)
    await vi.advanceTimersByTimeAsync(40)
    expect(await caught).toMatchObject({ code: 'not_found' })
    ch.drop()
    ch.connect()
    await vi.advanceTimersByTimeAsync(20)
    expect(readies.at(-1)).toEqual({ calls: 1, recovered: true })
    expect(statuses).toEqual(['open', 'reconnecting', 'open'])
  })
})
