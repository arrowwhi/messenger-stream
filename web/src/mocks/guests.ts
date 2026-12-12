// Гостевые ссылки подставного мира (`npm run dev:mock`): превью `/api/guest/{token}`,
// гостевые сессии и их токены для `/ws/guest`. Общий модуль для mocks/rest и mocks/ws.
//
// Ссылки с предсказуемыми токенами (открывать /g/<токен>):
//   demo    — идёт звонок, 3 участника, вход работает;
//   full    — в звонке уже 5 человек (превью: count = capacity);
//   busy    — превью показывает 1 свободное место, но вход отвечает 409 room_full;
//   revoked — ссылку отозвали (404 guest_link_invalid);
//   ended   — звонок закончился (404 guest_link_invalid);
//   любой другой токен — 404.
//
// Состояние (выданные сессии, отозванные и закончившиеся ссылки) хранится в sessionStorage,
// чтобы перезагрузка вкладки гостя вернула его в тот же звонок, как с настоящим сервером.

import type { S } from '../api/contract'
import { db } from './db'

const STORAGE_KEY = 'stream.mock.guests'

interface MockLink {
  /** Групповой чат seed, чьё название показывает превью. */
  chatId: number
  callId: string
  /** Пользователи seed в звонке, по порядку входа. */
  userIds: number[]
  /** Гости, которые уже в звонке (имена). */
  guests: string[]
  /** Чем ответить на вход, если превью говорит, что место есть. */
  join: 'ok' | 'room_full'
  initial: 'active' | 'revoked' | 'ended'
}

const LINKS: Record<string, MockLink> = {
  demo: {
    chatId: 20,
    callId: '7b6f1e2a-1c55-4d0e-8a7a-0f2b8f6b2c10',
    userIds: [1, 2, 3],
    guests: [],
    join: 'ok',
    initial: 'active',
  },
  full: {
    chatId: 20,
    callId: '2f0c9a4e-6b1d-4c3a-9e57-1d8b2a6c4f01',
    userIds: [1, 2, 3, 4],
    guests: ['Лёша'],
    join: 'room_full',
    initial: 'active',
  },
  busy: {
    chatId: 20,
    callId: 'c4a7e2d1-8f3b-4e6a-b5c9-0a1d2e3f4b5c',
    userIds: [1, 2, 3, 4],
    guests: [],
    join: 'room_full',
    initial: 'active',
  },
  revoked: {
    chatId: 20,
    callId: '9d8e7f6a-5b4c-4d3e-8f2a-1b0c9d8e7f6a',
    userIds: [1, 2],
    guests: [],
    join: 'ok',
    initial: 'revoked',
  },
  ended: {
    chatId: 20,
    callId: '0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d',
    userIds: [],
    guests: [],
    join: 'ok',
    initial: 'ended',
  },
}

export interface MockGuestSession {
  linkToken: string
  callId: string
  peer: S['CallPeer']
}

interface State {
  /** Ссылки, отозванные или закрытые сценарием (поверх `initial`). */
  closed: Record<string, 'revoked' | 'ended'>
  /** Выданные сессии по guest_token. */
  sessions: Record<string, MockGuestSession>
  /** Погасшие токены (звонок закончился, гость вышел сам): `/ws/guest` закрывает их кодом 4401. */
  dead: string[]
}

function emptyState(): State {
  return { closed: {}, sessions: {}, dead: [] }
}

function read(): State {
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY)
    return raw ? { ...emptyState(), ...(JSON.parse(raw) as Partial<State>) } : emptyState()
  } catch {
    return emptyState()
  }
}

let state = read()

function write(): void {
  try {
    sessionStorage.setItem(STORAGE_KEY, JSON.stringify(state))
  } catch {
    // sessionStorage недоступен — состояние живёт до перезагрузки.
  }
}

function linkState(token: string): 'active' | 'revoked' | 'ended' | null {
  const link = LINKS[token]
  if (!link) return null
  return state.closed[token] ?? link.initial
}

function shortId(): string {
  return crypto.randomUUID().replace(/-/g, '').slice(0, 16)
}

function participants(link: MockLink): S['CallParticipant'][] {
  const users = link.userIds.flatMap((id) => {
    const user = db.user(id)
    return user ? [{ peer_id: `peer-u${id}`, user_id: id, name: user.name, is_guest: false }] : []
  })
  const guests = link.guests.map((name, i) => ({
    peer_id: `peer-g${i + 1}`,
    user_id: null,
    name,
    is_guest: true,
  }))
  // Гости, вошедшие по ссылке в этой вкладке, здесь не считаются: место занимает
  // `call.join`, а подставной контроллер звонка гостя его не шлёт.
  return [...users, ...guests].slice(0, 5)
}

function chatTitle(link: MockLink): string {
  const viewer = link.userIds[0] ?? 1
  return db.chat(viewer, link.chatId)?.title ?? 'Поход вдоль реки'
}

export type PreviewResult = { ok: true; preview: S['GuestLinkPreview'] } | { ok: false }

export type SessionResult =
  { ok: true; session: S['GuestSession'] } | { ok: false; reason: 'invalid' | 'room_full' }

export const guests = {
  /** Превью ссылки; недействительная — `{ ok: false }` (404). */
  preview(token: string): PreviewResult {
    const link = LINKS[token]
    if (!link || linkState(token) !== 'active') return { ok: false }
    const list = participants(link)
    return {
      ok: true,
      preview: { chat_title: chatTitle(link), count: list.length, capacity: 5, participants: list },
    }
  },

  /** Гостевая сессия с именем `name` (уже проверенным). */
  createSession(token: string, name: string): SessionResult {
    const link = LINKS[token]
    if (!link || linkState(token) !== 'active') return { ok: false, reason: 'invalid' }
    if (link.join === 'room_full' || participants(link).length >= 5) {
      return { ok: false, reason: 'room_full' }
    }
    const guestToken = `mock-guest-${crypto.randomUUID()}`
    const peer: S['CallPeer'] = {
      peer_id: `guest-${shortId()}`,
      user_id: null,
      is_guest: true,
      name,
      muted: false,
      mic_available: true,
      reconnecting: false,
      joined_at: new Date().toISOString(),
    }
    state.sessions[guestToken] = { linkToken: token, callId: link.callId, peer }
    write()
    return { ok: true, session: { guest_token: guestToken, peer, call_id: link.callId } }
  },

  /** Сессия по токену гостя, если она выдана и не погасла. */
  session(guestToken: string): MockGuestSession | undefined {
    if (state.dead.includes(guestToken)) return undefined
    return state.sessions[guestToken]
  },

  /** Токен погас вместе со звонком (`/ws/guest` → 4401). */
  isDead(guestToken: string): boolean {
    return state.dead.includes(guestToken)
  },

  /** Сведения для `ready` гостя: название, участники звонка. */
  callOf(session: MockGuestSession): { chatId: number; participants: S['CallParticipant'][] } {
    const link = LINKS[session.linkToken]!
    return { chatId: link.chatId, participants: participants(link) }
  },

  /** Гость вышел сам (`call.leave`): его токен гаснет навсегда, ссылка остаётся живой. */
  expire(guestToken: string): void {
    if (state.dead.includes(guestToken)) return
    state.dead.push(guestToken)
    write()
  },

  /** Отозвать ссылку: вошедшие гости остаются, новый вход — 404. */
  revoke(token = 'demo'): void {
    if (!LINKS[token]) throw new Error(`Нет подставной ссылки ${token}`)
    state.closed[token] = 'revoked'
    write()
  },

  /**
   * Звонок по ссылке закончился: ссылка и все её гостевые токены гаснут. Возвращает
   * погасшие токены с id звонка (кому слать `call.ended`).
   */
  end(token = 'demo'): { guestToken: string; callId: string; chatId: number }[] {
    const link = LINKS[token]
    if (!link) throw new Error(`Нет подставной ссылки ${token}`)
    state.closed[token] = 'ended'
    const ended = Object.entries(state.sessions)
      .filter(([guestToken, s]) => s.linkToken === token && !state.dead.includes(guestToken))
      .map(([guestToken, s]) => ({ guestToken, callId: s.callId, chatId: link.chatId }))
    state.dead.push(...ended.map((e) => e.guestToken))
    write()
    return ended
  },

  /** Все ссылки снова как в начале, сессии забыты. */
  reset(): void {
    state = emptyState()
    write()
  },
}
