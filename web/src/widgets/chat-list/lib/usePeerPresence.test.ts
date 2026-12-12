// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PresenceUser, ServerMessage } from '@/api/generated/ws'
import { minuteClockRunning } from '@/shared/hooks/useMinuteClock'
import { connectRealtimeSource, resetPresence, type RealtimeSource } from '@/shared/realtime'
import { usePeerPresence } from './usePeerPresence'

const PEER = 2
const MIN = 60 * 1000

/** Источник кадров, которым управляет тест. */
function connect() {
  let frameFn: ((frame: ServerMessage, info: { recovered: boolean }) => void) | null = null
  const source: RealtimeSource = {
    subscribe(fn) {
      frameFn = fn
      return () => {
        frameFn = null
      }
    },
    send: () => true,
    status: () => 'online',
    onStatus: () => () => undefined,
  }
  detach = connectRealtimeSource(source)
  const emit = (frame: ServerMessage) => act(() => frameFn?.(frame, { recovered: false }))
  emit({
    type: 'ready',
    payload: {
      user_id: 1,
      peer: null,
      server_time: new Date().toISOString(),
      calls: [],
      ringing: [],
    },
  })
  return {
    snapshot: (users: PresenceUser[]) => emit({ type: 'presence.snapshot', payload: { users } }),
    changed: (user: PresenceUser) => emit({ type: 'presence.changed', payload: user }),
  }
}

let detach: (() => void) | null = null

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date(2026, 11, 12, 15, 0, 0))
})

afterEach(() => {
  detach?.()
  detach = null
  resetPresence()
  vi.useRealTimers()
})

const minutesAgo = (n: number) => new Date(Date.now() - n * MIN).toISOString()

describe('usePeerPresence', () => {
  it('в сети — точка, без плашки и без минутных часов', () => {
    const src = connect()
    src.snapshot([{ user_id: PEER, online: true, last_seen_at: null }])
    const { result } = renderHook(() => usePeerPresence(PEER))
    expect(result.current).toEqual({ online: true, badge: '', label: 'в сети' })
    expect(minuteClockRunning()).toBe(false)
  })

  it('группа (нет собеседника) и неизвестный статус — ничего', () => {
    const src = connect()
    src.snapshot([{ user_id: PEER, online: false, last_seen_at: minutesAgo(5) }])
    expect(renderHook(() => usePeerPresence(null)).result.current).toEqual({
      online: false,
      badge: '',
      label: '',
    })
    expect(renderHook(() => usePeerPresence(99)).result.current.badge).toBe('')
    expect(minuteClockRunning()).toBe(false)
  })

  it('не в сети: плашка и полная фраза, обновляются по таймеру', () => {
    const src = connect()
    src.snapshot([{ user_id: PEER, online: false, last_seen_at: minutesAgo(5) }])
    const { result, unmount } = renderHook(() => usePeerPresence(PEER))
    expect(result.current).toEqual({
      online: false,
      badge: '5 мин',
      label: 'был(а) в сети 5 минут назад',
    })
    expect(minuteClockRunning()).toBe(true)

    act(() => vi.advanceTimersByTime(MIN))
    expect(result.current.badge).toBe('6 мин')
    expect(result.current.label).toBe('был(а) в сети 6 минут назад')

    unmount()
    expect(minuteClockRunning()).toBe(false)
  })

  it('по presence.changed: ушёл — плашка «сейчас», вернулся — точка и часы остановлены', () => {
    const src = connect()
    src.snapshot([{ user_id: PEER, online: true, last_seen_at: null }])
    const { result } = renderHook(() => usePeerPresence(PEER))

    src.changed({ user_id: PEER, online: false, last_seen_at: minutesAgo(0) })
    expect(result.current.badge).toBe('сейчас')
    expect(result.current.online).toBe(false)
    expect(minuteClockRunning()).toBe(true)

    src.changed({ user_id: PEER, online: true, last_seen_at: null })
    expect(result.current).toEqual({ online: true, badge: '', label: 'в сети' })
    expect(minuteClockRunning()).toBe(false)
  })

  it('старше 7 суток: плашки нет, полная фраза в подписи есть', () => {
    const src = connect()
    src.snapshot([{ user_id: PEER, online: false, last_seen_at: minutesAgo(8 * 24 * 60) }])
    const { result } = renderHook(() => usePeerPresence(PEER))
    expect(result.current.badge).toBe('')
    expect(result.current.label).toBe('был(а) в сети 4 декабря в 15:00')
  })
})
