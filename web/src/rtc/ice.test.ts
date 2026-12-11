import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { IceProvider, refreshDelayMs, toRtcIceServers } from './ice'

describe('ICE-серверы', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('переводит в RTCIceServer без пустых полей', () => {
    expect(
      toRtcIceServers({
        ice_servers: [
          { urls: ['stun:s.example:3478'] },
          { urls: ['turn:t.example:3478'], username: 'u', credential: 'c' },
        ],
        ttl: 600,
      }),
    ).toEqual([
      { urls: ['stun:s.example:3478'] },
      { urls: ['turn:t.example:3478'], username: 'u', credential: 'c' },
    ])
  })

  it('обновляет до истечения ttl и раздаёт новым подписчикам', async () => {
    expect(refreshDelayMs(600)).toBe(480_000)
    expect(refreshDelayMs(1)).toBe(5_000)
    let n = 0
    const p = new IceProvider(() =>
      Promise.resolve({ ice_servers: [{ urls: [`turn:${++n}`] }], ttl: 100 }),
    )
    const updates: string[] = []
    p.onUpdate((s) => updates.push(String(s[0]!.urls)))
    expect(await p.get()).toEqual([{ urls: ['turn:1'] }])
    expect(await p.get()).toEqual([{ urls: ['turn:1'] }]) // из кэша
    await vi.advanceTimersByTimeAsync(80_000)
    expect(updates).toEqual(['turn:1', 'turn:2'])
    expect(p.peek()).toEqual([{ urls: ['turn:2'] }])
    p.stop()
    await vi.advanceTimersByTimeAsync(200_000)
    expect(n).toBe(2)
  })

  it('ошибка запроса — пустой список и повтор позже', async () => {
    let fail = true
    const p = new IceProvider(() =>
      fail
        ? Promise.reject(new Error('net'))
        : Promise.resolve({ ice_servers: [{ urls: ['stun:x'] }], ttl: 60 }),
    )
    expect(await p.get()).toEqual([])
    expect(p.lastError).toBeInstanceOf(Error)
    fail = false
    await vi.advanceTimersByTimeAsync(15_000)
    expect(p.peek()).toEqual([{ urls: ['stun:x'] }])
    p.stop()
  })
})
