// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { minuteClockRunning, useMinuteClock } from './useMinuteClock'

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date(2026, 11, 12, 15, 0, 0))
})

afterEach(() => {
  vi.useRealTimers()
})

describe('useMinuteClock', () => {
  it('один таймер на всех, тикает раз в минуту, пока есть подписчики', () => {
    expect(minuteClockRunning()).toBe(false)
    const a = renderHook(() => useMinuteClock())
    const b = renderHook(() => useMinuteClock())
    expect(minuteClockRunning()).toBe(true)
    const start = a.result.current

    act(() => vi.advanceTimersByTime(60_000))
    expect(a.result.current - start).toBe(60_000)
    expect(b.result.current).toBe(a.result.current)

    a.unmount()
    expect(minuteClockRunning()).toBe(true)
    b.unmount()
    expect(minuteClockRunning()).toBe(false)
  })
})

describe('useMinuteClock(false)', () => {
  it('без подписки: таймер не заводится, значение 0; включение подписывает', () => {
    const hook = renderHook(({ enabled }) => useMinuteClock(enabled), {
      initialProps: { enabled: false },
    })
    expect(hook.result.current).toBe(0)
    expect(minuteClockRunning()).toBe(false)

    hook.rerender({ enabled: true })
    expect(minuteClockRunning()).toBe(true)
    expect(hook.result.current).toBe(Date.now())

    hook.rerender({ enabled: false })
    expect(minuteClockRunning()).toBe(false)
    hook.unmount()
  })
})

describe('useMinuteClock: часы долго стояли', () => {
  it('первое значение при монтировании и при включении — свежее, без старого тика', () => {
    const first = renderHook(() => useMinuteClock())
    act(() => vi.advanceTimersByTime(60_000))
    first.unmount()
    expect(minuteClockRunning()).toBe(false)

    vi.setSystemTime(Date.now() + 10 * 60_000)
    const seen: number[] = []
    const mounted = renderHook(() => {
      const value = useMinuteClock()
      seen.push(value)
      return value
    })
    expect(seen[0]).toBe(Date.now())
    mounted.unmount()

    vi.setSystemTime(Date.now() + 10 * 60_000)
    const toggled: number[] = []
    const hook = renderHook(
      ({ enabled }) => {
        const value = useMinuteClock(enabled)
        toggled.push(value)
        return value
      },
      { initialProps: { enabled: false } },
    )
    toggled.length = 0
    hook.rerender({ enabled: true })
    expect(toggled[0]).toBe(Date.now())
    hook.unmount()
  })
})
