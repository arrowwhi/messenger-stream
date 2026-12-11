import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { CallChannel, WsStatus } from '@/ws'
import { DevSignalingChannel } from './dev/clientChannel'
import { connectToRoom } from './dev/memory'
import { MockRoom } from './dev/room'
import { type SignalingChannel, isOpenStatus } from './signaling'

// Настоящий `callChannel` из `@/ws` подставляется в движок без адаптера (сам движок `@/ws` не
// импортирует — только этот тест, и только типы). Если формы разойдутся, сломается typecheck.
type Assert<T extends true> = T
export type CallChannelFitsEngine = Assert<CallChannel extends SignalingChannel ? true : false>

/** Все формы настоящего статуса `@/ws`: открыт только `{ kind: 'open' }`. */
const wsStatuses: WsStatus[] = [
  { kind: 'idle' },
  { kind: 'connecting' },
  { kind: 'open' },
  { kind: 'reconnecting', attempt: 1, nextAt: null },
  { kind: 'offline' },
  { kind: 'closed', reason: 'auth' },
]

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
    expect(wsStatuses.filter(isOpenStatus)).toEqual([{ kind: 'open' }])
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
