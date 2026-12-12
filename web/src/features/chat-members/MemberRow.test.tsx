// @vitest-environment jsdom
import { act, render } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PresenceUser, ServerMessage } from '@/api/generated/ws'
import { connectRealtimeSource, resetPresence, type RealtimeSource } from '@/shared/realtime'
import { MemberRow } from './MemberRow'

const ME = 1
const ANNA = { id: 2, login: 'anna', name: 'Анна Смирнова' }
const MIN = 60 * 1000

let detach: (() => void) | null = null

/** Подключить управляемый тестом источник и разослать снимок присутствия. */
function snapshot(users: PresenceUser[]) {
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
      user_id: ME,
      peer: null,
      server_time: new Date().toISOString(),
      calls: [],
      ringing: [],
    },
  })
  emit({ type: 'presence.snapshot', payload: { users } })
  return { changed: (u: PresenceUser) => emit({ type: 'presence.changed', payload: u }) }
}

/** Вторая строка: логин и статус. */
function loginLine(container: HTMLElement): string {
  return container.querySelector('.login')?.textContent ?? ''
}

function hiddenOnline(container: HTMLElement): boolean {
  return [...container.querySelectorAll('.visually-hidden')].some((el) =>
    el.textContent?.includes('в сети'),
  )
}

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

describe('MemberRow: статус после логина', () => {
  it('в сети: «@anna · в сети», скрытого «, в сети» нет, разделитель скрыт', () => {
    snapshot([{ user_id: ANNA.id, online: true, last_seen_at: null }])
    const { container } = render(<MemberRow meId={ME} user={ANNA} />)
    expect(loginLine(container)).toBe('@anna · в сети')
    expect(hiddenOnline(container)).toBe(false)
    expect(container.querySelector('.login [aria-hidden="true"]')?.textContent).toBe(' · ')
  })

  it('не в сети: полная фраза, обновляется раз в минуту и по presence.changed', () => {
    const src = snapshot([
      {
        user_id: ANNA.id,
        online: false,
        last_seen_at: new Date(Date.now() - 5 * MIN).toISOString(),
      },
    ])
    const { container } = render(<MemberRow meId={ME} user={ANNA} />)
    expect(loginLine(container)).toBe('@anna · был(а) в сети 5 минут назад')

    act(() => vi.advanceTimersByTime(MIN))
    expect(loginLine(container)).toBe('@anna · был(а) в сети 6 минут назад')

    src.changed({ user_id: ANNA.id, online: true, last_seen_at: null })
    expect(loginLine(container)).toBe('@anna · в сети')
  })

  it('статус неизвестен — только логин', () => {
    snapshot([])
    const { container } = render(<MemberRow meId={ME} user={ANNA} />)
    expect(loginLine(container)).toBe('@anna')
  })

  it('у себя статуса нет', () => {
    snapshot([{ user_id: ME, online: true, last_seen_at: null }])
    const me = { id: ME, login: 'ivan', name: 'Иван' }
    const { container } = render(<MemberRow meId={ME} user={me} />)
    expect(loginLine(container)).toBe('@ivan')
    expect(container.querySelector('.dot')).toBeNull()
  })
})
