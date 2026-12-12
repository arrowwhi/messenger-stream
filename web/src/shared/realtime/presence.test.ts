// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ServerMessage } from '@/api/generated/ws'
import { countOnline, getPresence, resetPresence, useOnlineCount, usePresence } from './presence'
import { connectRealtimeSource, realtime, type RealtimeSource, type SourceStatus } from './realtime'

/** Источник кадров, которым управляет тест. */
function fakeSource() {
  let frameFn: ((frame: ServerMessage, info: { recovered: boolean }) => void) | null = null
  let statusFn: ((s: SourceStatus) => void) | null = null
  let status: SourceStatus = 'online'
  const source: RealtimeSource = {
    subscribe(fn) {
      frameFn = fn
      return () => {
        frameFn = null
      }
    },
    send: () => true,
    status: () => status,
    onStatus(fn) {
      statusFn = fn
      return () => {
        statusFn = null
      }
    },
  }
  return {
    source,
    emit(frame: ServerMessage) {
      act(() => frameFn?.(frame, { recovered: false }))
    },
    setStatus(next: SourceStatus) {
      status = next
      act(() => statusFn?.(next))
    },
  }
}

const ready = (userId: number): ServerMessage => ({
  type: 'ready',
  payload: {
    user_id: userId,
    peer: null,
    server_time: '2026-12-12T12:00:00Z',
    calls: [],
    ringing: [],
  },
})

let detach: (() => void) | null = null

function connect() {
  const src = fakeSource()
  detach = connectRealtimeSource(src.source)
  src.emit(ready(1))
  return src
}

afterEach(() => {
  detach?.()
  detach = null
  resetPresence()
})

describe('presence', () => {
  it('снимок заменяет состояние целиком', () => {
    const src = connect()
    src.emit({
      type: 'presence.snapshot',
      payload: {
        users: [
          { user_id: 2, online: true, last_seen_at: null },
          { user_id: 3, online: false, last_seen_at: '2026-12-12T11:00:00Z' },
        ],
      },
    })
    expect(getPresence(2)).toEqual({ online: true, lastSeenAt: null })
    expect(getPresence(3)).toEqual({ online: false, lastSeenAt: '2026-12-12T11:00:00Z' })

    src.emit({
      type: 'presence.snapshot',
      payload: { users: [{ user_id: 3, online: true, last_seen_at: null }] },
    })
    expect(getPresence(2)).toBeNull()
    expect(getPresence(3)?.online).toBe(true)
  })

  it('changed обновляет одного; last_seen_at только у вне сети', () => {
    const src = connect()
    src.emit({
      type: 'presence.snapshot',
      payload: { users: [{ user_id: 2, online: true, last_seen_at: null }] },
    })
    src.emit({
      type: 'presence.changed',
      payload: { user_id: 2, online: false, last_seen_at: '2026-12-12T11:59:00Z' },
    })
    expect(getPresence(2)).toEqual({ online: false, lastSeenAt: '2026-12-12T11:59:00Z' })
    src.emit({
      type: 'presence.changed',
      payload: { user_id: 4, online: true, last_seen_at: '2026-12-12T10:00:00Z' },
    })
    expect(getPresence(4)).toEqual({ online: true, lastSeenAt: null })
  })

  it('браузер offline → online при живом сокете: статусы сохранены', () => {
    const src = connect()
    src.emit({
      type: 'presence.snapshot',
      payload: { users: [{ user_id: 2, online: true, last_seen_at: null }] },
    })
    const onLine = vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
    act(() => window.dispatchEvent(new Event('offline')))
    expect(realtime.status()).toBe('offline')
    expect(getPresence(2)?.online).toBe(true)
    onLine.mockReturnValue(true)
    act(() => window.dispatchEvent(new Event('online')))
    expect(realtime.status()).toBe('online')
    expect(getPresence(2)?.online).toBe(true)
    onLine.mockRestore()
  })

  it('разрыв сокета и отключение источника сбрасывают статусы', () => {
    const src = connect()
    const snapshot: ServerMessage = {
      type: 'presence.snapshot',
      payload: { users: [{ user_id: 2, online: true, last_seen_at: null }] },
    }
    src.emit(snapshot)
    src.setStatus('reconnecting')
    expect(getPresence(2)).toBeNull()

    src.setStatus('online')
    src.emit(ready(1))
    src.emit(snapshot)
    expect(getPresence(2)?.online).toBe(true)
    act(() => detach?.())
    detach = null
    expect(getPresence(2)).toBeNull()
  })

  it('счётчик в сети не учитывает себя; хуки обновляются', () => {
    const src = connect()
    const ids = [1, 2, 3, 4]
    const { result } = renderHook(() => ({ count: useOnlineCount(ids), two: usePresence(2) }))
    expect(result.current.count).toBe(0)
    expect(result.current.two).toBeNull()
    src.emit({
      type: 'presence.snapshot',
      payload: {
        users: [
          { user_id: 1, online: true, last_seen_at: null },
          { user_id: 2, online: true, last_seen_at: null },
          { user_id: 3, online: false, last_seen_at: null },
        ],
      },
    })
    expect(result.current.count).toBe(1)
    expect(result.current.two?.online).toBe(true)
    src.emit({
      type: 'presence.changed',
      payload: { user_id: 3, online: true, last_seen_at: null },
    })
    expect(result.current.count).toBe(2)
    expect(countOnline([2, 3, 4])).toBe(2)
  })
})
