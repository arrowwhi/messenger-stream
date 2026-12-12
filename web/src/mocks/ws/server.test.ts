// @vitest-environment jsdom
// Подставной сервер `/ws/guest`: закрытие 4401 после `call.ended` и после своего `call.leave`
// идёт строго после предыдущих кадров, токен после этого гаснет.

import { afterEach, describe, expect, it, vi } from 'vitest'
import { guests } from '../guests'
import { scenarios } from './scenarios'
import { server } from './server'
import { MockSocket } from './socket'

type Seen = { type: string; payload?: unknown } | { close: number }

/** Гостевое соединение подставного сервера и всё, что оно получило, по порядку. */
function connectGuest() {
  const socket = new MockSocket('ws://localhost/ws/guest', '/ws/guest', server)
  const seen: Seen[] = []
  socket.addEventListener('message', (ev) => {
    const frame = JSON.parse((ev as MessageEvent<string>).data) as {
      type: string
      payload: unknown
    }
    seen.push({ type: frame.type, payload: frame.payload })
  })
  socket.addEventListener('close', (ev) => seen.push({ close: (ev as CloseEvent).code }))
  return { socket, seen }
}

/** Подключиться с токеном и дождаться `ready`. */
async function readyGuest(token: string) {
  const conn = connectGuest()
  await vi.waitFor(() => expect(conn.socket.isOpen()).toBe(true))
  conn.socket.send(JSON.stringify({ type: 'guest.auth', payload: { guest_token: token } }))
  await vi.waitFor(() => expect(conn.seen[0]).toMatchObject({ type: 'ready' }))
  return conn
}

function newSession() {
  const created = guests.createSession('demo', 'Катя')
  if (!created.ok) throw new Error('подставная сессия не выдана')
  return created.session
}

afterEach(() => {
  guests.reset()
})

describe('подставной /ws/guest: закрытие 4401', () => {
  it('call.leave гостя: call.peer.left {left} о себе → ack → 4401, токен погас', async () => {
    const session = newSession()
    const { socket, seen } = await readyGuest(session.guest_token)

    socket.send(
      JSON.stringify({ type: 'call.leave', id: 'c-1', payload: { call_id: session.call_id } }),
    )
    await vi.waitFor(() => expect(seen.at(-1)).toEqual({ close: 4401 }))
    expect(seen.slice(1)).toEqual([
      {
        type: 'call.peer.left',
        payload: { call_id: session.call_id, peer_id: session.peer.peer_id, reason: 'left' },
      },
      { type: 'ack', payload: { id: 'c-1' } },
      { close: 4401 },
    ])
    expect(guests.isDead(session.guest_token)).toBe(true)
    // Ссылка после своего выхода жива: можно войти заново с новой сессией.
    expect(guests.preview('demo').ok).toBe(true)

    // Повторный guest.auth погасшим токеном — 4401 без ready.
    const again = connectGuest()
    await vi.waitFor(() => expect(again.socket.isOpen()).toBe(true))
    again.socket.send(
      JSON.stringify({ type: 'guest.auth', payload: { guest_token: session.guest_token } }),
    )
    await vi.waitFor(() => expect(again.seen).toEqual([{ close: 4401 }]))
  })

  it('call.leave чужого звонка — not_in_call, соединение остаётся', async () => {
    const session = newSession()
    const { socket, seen } = await readyGuest(session.guest_token)
    socket.send(JSON.stringify({ type: 'call.leave', id: 'c-2', payload: { call_id: 'other' } }))
    await vi.waitFor(() => expect(seen).toHaveLength(2))
    expect(seen[1]).toMatchObject({ type: 'error', payload: { id: 'c-2', code: 'not_in_call' } })
    expect(socket.isOpen()).toBe(true)
    expect(guests.isDead(session.guest_token)).toBe(false)
    socket.close()
  })

  it('конец звонка (guestCallEnded): call.ended → 4401, ссылка и токен погасли', async () => {
    const session = newSession()
    const { seen } = await readyGuest(session.guest_token)

    scenarios.guestCallEnded('demo')
    await vi.waitFor(() => expect(seen.at(-1)).toEqual({ close: 4401 }))
    expect(seen.slice(1)).toEqual([
      {
        type: 'call.ended',
        payload: { call_id: session.call_id, chat_id: 20, reason: 'ended' },
      },
      { close: 4401 },
    ])
    expect(guests.isDead(session.guest_token)).toBe(true)
    expect(guests.preview('demo').ok).toBe(false)
  })
})
