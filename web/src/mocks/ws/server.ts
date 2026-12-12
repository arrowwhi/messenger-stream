// Подставной сервер WebSocket: соединения, ответы на кадры клиента и события из шины
// фактов (mocks/bus.ts), переведённые в кадры протокола глазами получателя.
//
// Пользователь соединения — `db.currentUserId()` на момент подключения (в подставном
// мире «cookie» — это sessionStorage). Смена или выход пользователя закрывает его
// соединения кодом 4401. Звонки пользователя ведёт общий для вкладок подставной сервер
// звонков (calls.ts): кадры `call.*` уходят ему, его кадры приходят сюда адресно. Гостевой
// канал звонков не ведёт: команды звонка гостя получают правдоподобный error, кроме
// `call.leave` выданной сессии — на него, как настоящий сервер, `call.peer.left {left}` о себе,
// `ack` и закрытие 4401 (токен гаснет).

import type { components } from '../../api/generated/rest'
import type {
  CallSummary,
  Chat as WireChat,
  ClientMessage,
  Message as WireMessage,
  Reaction as WireReaction,
  ReadyPayload,
  ServerMessage,
  WsErrorCode,
} from '../../api/generated/ws'
import { bus } from '../bus'
import { db, withViewer } from '../db'
import { guests, type MockGuestSession } from '../guests'
import { CallHub, type CallFrame } from './calls'
import { contactsOf, presenceUser, resetPresence, setOnline, snapshotFor } from './presence'
import type { MockPath, MockServerSide, MockSocket } from './socket'

/** Через сколько «сервер» принимает соединение, мс. */
const OPEN_DELAY_MS = 120
/** Гость обязан прислать guest.auth за столько, мс (иначе 4408). */
const GUEST_AUTH_TIMEOUT_MS = 5_000
/** Токен гостя, который сервер считает неверным (4401) — для проверки. */
export const BAD_GUEST_TOKEN = 'bad'

interface Connection {
  /** Id соединения для сервера звонков (общий для вкладок). */
  id: string
  socket: MockSocket
  path: MockPath
  /** Пользователь соединения `/ws`; null — гость или ещё не принят. */
  userId: number | null
  /** Токен гостя после `guest.auth`. */
  guestToken: string | null
  guestTimer: ReturnType<typeof setTimeout> | null
  /** Пришёл ли уже `ready`. */
  ready: boolean
  /** Круг видимости последнего `presence.snapshot` (id через запятую). */
  contacts: string
}

type S = components['schemas']

// Типы REST и WebSocket сгенерированы разными инструментами из одних схем: для
// `minItems: 1` json-schema-to-typescript даёт кортеж `[number, ...number[]]`, а
// openapi-typescript — `number[]`. Данные db схеме соответствуют (пустых `user_ids` он
// не создаёт), поэтому здесь только приведение типа.
const wireChat = (chat: S['Chat']) => chat as WireChat
const wireMessage = (message: S['Message']) => message as WireMessage
const wireReactions = (reactions: S['Reaction'][]) => reactions as WireReaction[]

const connections = new Map<MockSocket, Connection>()
let connSeq = 0
/** Сервер звонков; создаётся в setup (нужны BroadcastChannel и Web Locks браузера). */
let hub: CallHub | null = null

function send(conn: Connection, frame: ServerMessage): void {
  conn.socket.serverSend(frame)
}

function close(conn: Connection, code: number, reason = ''): void {
  if (conn.guestTimer) clearTimeout(conn.guestTimer)
  connections.delete(conn.socket)
  hub?.bye(conn.id)
  conn.socket.serverClose(code, reason)
}

function error(conn: Connection, id: string | undefined, code: WsErrorCode, message: string): void {
  send(conn, {
    type: 'error',
    payload: id === undefined ? { code, message } : { id, code, message },
  })
}

function ack(conn: Connection, id: string | undefined, callId?: string): void {
  if (id === undefined) return
  send(conn, { type: 'ack', payload: callId === undefined ? { id } : { id, call_id: callId } })
}

/** Принятые соединения пользователя (готовые получать события). */
function userConnections(): Connection[] {
  return [...connections.values()].filter((c) => c.ready && c.userId !== null)
}

function readyForUser(userId: number): ReadyPayload {
  const world = hub?.readyFor(userId) ?? { calls: [], ringing: [] }
  // Идущие звонки — только в чатах пользователя (по своему db вкладки).
  const calls = world.calls.filter((c) => db.chat(userId, c.chat_id) !== undefined)
  return {
    user_id: userId,
    peer: null,
    server_time: new Date().toISOString(),
    calls,
    ringing: world.ringing,
  }
}

/**
 * Ready гостя: своё место и «свой звонок». Токен, выданный подставным REST
 * (`POST /api/guest/{token}/session`, mocks/guests.ts), — с именем и звонком этой
 * сессии; любой другой (сценарий «Гость» панели) — безымянный гость в первой группе.
 */
function readyForGuest(token: string): ReadyPayload {
  const issued = guests.session(token)
  return issued ? readyForIssuedGuest(issued) : readyForAnyGuest(token)
}

function readyForIssuedGuest(session: MockGuestSession): ReadyPayload {
  const now = new Date().toISOString()
  const { chatId, participants } = guests.callOf(session)
  const self = {
    peer_id: session.peer.peer_id,
    user_id: null,
    name: session.peer.name,
    is_guest: true,
  }
  const all = [...participants, self]
  const call: CallSummary = {
    call_id: session.callId,
    chat_id: chatId,
    kind: 'group',
    count: all.length,
    capacity: 5,
    // maxItems: 5 в схеме WS даёт кортеж; список уже не длиннее пяти (mocks/guests.ts).
    participants: all.slice(0, 5) as CallSummary['participants'],
    started_at: now,
  }
  return {
    user_id: null,
    peer: session.peer,
    server_time: now,
    calls: [call],
    ringing: [],
  }
}

function readyForAnyGuest(token: string): ReadyPayload {
  const now = new Date().toISOString()
  const someone = db.users()[0]
  const group = someone ? db.chats(someone.id).find((c) => c.type === 'group') : undefined
  const peerId = `guest-${token.slice(0, 8)}`
  const call: CallSummary = {
    call_id: 'mock-guest-call',
    chat_id: group?.id ?? 0,
    kind: 'group',
    count: 1,
    capacity: 5,
    participants: [{ peer_id: peerId, user_id: null, name: 'Гость', is_guest: true }],
    started_at: now,
  }
  return {
    user_id: null,
    peer: {
      peer_id: peerId,
      user_id: null,
      is_guest: true,
      name: 'Гость',
      muted: false,
      mic_available: true,
      reconnecting: false,
      joined_at: now,
    },
    server_time: now,
    calls: [call],
    ringing: [],
  }
}

// ——— Кадры клиента ———

function parseClient(data: string): ClientMessage | null {
  try {
    const raw: unknown = JSON.parse(data)
    if (typeof raw !== 'object' || raw === null) return null
    const frame = raw as { type?: unknown; payload?: unknown }
    if (typeof frame.type !== 'string' || typeof frame.payload !== 'object' || !frame.payload) {
      return null
    }
    return raw as ClientMessage
  } catch {
    return null
  }
}

const NO_CALLS = 'В подставном режиме гость в звонок не входит'

/** Кадр звонка: пользователя — серверу звонков, гостя — правдоподобная ошибка. */
function handleCall(conn: Connection, frame: CallFrame): void {
  const id = frame.id
  if (conn.userId !== null && hub) {
    const user = db.user(conn.userId)
    hub.handle(conn.id, { userId: conn.userId, name: user?.name ?? 'Участник' }, frame)
    return
  }
  if (frame.type === 'call.leave' && conn.guestToken !== null) {
    leaveGuest(conn, conn.guestToken, id, frame.payload.call_id)
    return
  }
  if (frame.type === 'call.join' || frame.type === 'call.invite') {
    error(conn, id, 'not_found', NO_CALLS)
  } else if (
    frame.type === 'call.accept' ||
    frame.type === 'call.decline' ||
    frame.type === 'call.cancel'
  ) {
    error(conn, id, 'call_ended', 'Вызов уже закончился')
  } else {
    error(conn, id, 'not_in_call', 'Вы не в звонке')
  }
}

/**
 * Гость вышел сам (`call.leave` выданной сессии): `call.peer.left {left}` о себе, `ack`,
 * затем закрытие 4401 — строго после этих кадров (одна очередь сокета). Токен гаснет:
 * повторный `guest.auth` с ним — тоже 4401.
 */
function leaveGuest(conn: Connection, token: string, id: string | undefined, callId: string): void {
  const session = guests.session(token)
  if (!session || session.callId !== callId) {
    error(conn, id, 'not_in_call', 'Вы не в звонке')
    return
  }
  send(conn, {
    type: 'call.peer.left',
    payload: { call_id: callId, peer_id: session.peer.peer_id, reason: 'left' },
  })
  ack(conn, id)
  guests.expire(token)
  close(conn, 4401, 'left')
}

function handle(conn: Connection, frame: ClientMessage): void {
  const id = frame.id
  if (conn.path === '/ws/guest' && conn.guestToken === null) {
    if (frame.type !== 'guest.auth') {
      error(conn, id, 'unauthorized', 'Сначала нужен guest.auth')
      return
    }
    authGuest(conn, frame.payload.guest_token)
    return
  }

  switch (frame.type) {
    case 'ping':
      send(conn, { type: 'pong', payload: {} })
      return
    case 'typing':
      // Собеседников в подставном мире нет — кадр некому пересылать.
      ack(conn, id)
      return
    case 'guest.auth':
      error(conn, id, 'bad_request', 'Соединение уже аутентифицировано')
      return
    case 'call.accept':
    case 'call.decline':
    case 'call.invite':
    case 'call.join':
    case 'call.cancel':
    case 'call.leave':
    case 'call.signal':
    case 'call.media':
    case 'call.screen.start':
    case 'call.screen.stop':
    case 'call.chat.send':
      handleCall(conn, frame)
      return
    default: {
      const unknown: never = frame
      void unknown
      error(conn, id, 'bad_request', 'Неизвестный тип кадра')
    }
  }
}

function authGuest(conn: Connection, token: string): void {
  if (conn.guestTimer) clearTimeout(conn.guestTimer)
  conn.guestTimer = null
  // Погасший токен (звонок закончился, mocks/guests.ts) — тоже 4401, как у сервера.
  if (!token || token === BAD_GUEST_TOKEN || guests.isDead(token)) {
    close(conn, 4401, 'guest token invalid')
    return
  }
  // Гость с тем же токеном — одно соединение: прежнее вытесняется (4409).
  for (const other of connections.values()) {
    if (other !== conn && other.guestToken === token) close(other, 4409, 'replaced')
  }
  conn.guestToken = token
  conn.ready = true
  send(conn, { type: 'ready', payload: readyForGuest(token) })
}

export const server: MockServerSide = {
  accept(socket, path) {
    const conn: Connection = {
      id: `ws${++connSeq}-${Math.random().toString(36).slice(2, 8)}`,
      socket,
      path,
      userId: null,
      guestToken: null,
      guestTimer: null,
      ready: false,
      contacts: '',
    }
    connections.set(socket, conn)
    setTimeout(() => {
      if (!connections.has(socket)) return
      socket.serverOpen()
      if (path === '/ws/guest') {
        conn.guestTimer = setTimeout(
          () => close(conn, 4408, 'guest.auth timeout'),
          GUEST_AUTH_TIMEOUT_MS,
        )
        return
      }
      const userId = db.currentUserId()
      if (userId === null) {
        close(conn, 4401, 'unauthorized')
        return
      }
      conn.userId = userId
      conn.ready = true
      send(conn, { type: 'ready', payload: readyForUser(userId) })
      sendPresenceSnapshot(conn)
    }, OPEN_DELAY_MS)
  },

  receive(socket, data) {
    const conn = connections.get(socket)
    if (!conn) return
    const frame = parseClient(data)
    if (!frame) {
      error(conn, undefined, 'bad_request', 'Кадр не по схеме')
      return
    }
    handle(conn, frame)
  },

  closedByClient(socket) {
    const conn = connections.get(socket)
    if (!conn) return
    if (conn.guestTimer) clearTimeout(conn.guestTimer)
    connections.delete(socket)
    hub?.bye(conn.id)
  },
}

/** Запустить сервер звонков (общий для вкладок) и связать его с соединениями вкладки. */
export function startCalls(): void {
  if (hub) return
  hub = new CallHub({
    deliver(connId, frame) {
      for (const c of connections.values()) if (c.id === connId && c.ready) send(c, frame)
    },
    toUser(userId, frame, exceptConn) {
      for (const c of userConnections()) {
        if (c.userId === userId && c.id !== exceptConn) send(c, frame)
      }
    },
    summary(chatId, call) {
      for (const c of userConnections()) {
        if (db.chat(c.userId!, chatId))
          send(c, { type: 'call.summary', payload: { chat_id: chatId, call } })
      }
    },
    reset() {
      // Сменился хозяин звонков — как рестарт сервера: обрыв, переподключение, новый ready.
      closeAll(1006)
    },
  })
  const calls = hub
  db.setCallSource(
    (chatId) => calls.callOf(chatId) as ReturnType<Parameters<typeof db.setCallSource>[0]>,
  )
}

// ——— Управление из сценариев ———

/** Закрыть все соединения (пользователя и гостя) кодом `code`. */
export function closeAll(code: number, reason = ''): number {
  const all = [...connections.values()]
  for (const conn of all) close(conn, code, reason)
  return all.length
}

/** Кадр всем соединениям текущего пользователя. */
export function sendToUser(userId: number, frame: ServerMessage): number {
  const targets = userConnections().filter((c) => c.userId === userId)
  for (const c of targets) send(c, frame)
  return targets.length
}

/** Входящий вызов от `fromId` в личном чате `chatId` всем вкладкам `toId` (звонящего нет). */
export function ring(chatId: number, fromId: number, toId: number): void {
  hub?.phantomRing(chatId, fromId, toId)
}

/** `presence.snapshot` соединению пользователя: статусы его соседей по чатам. */
function sendPresenceSnapshot(conn: Connection): void {
  const viewer = conn.userId!
  conn.contacts = contactsOf(viewer).join(',')
  send(conn, { type: 'presence.snapshot', payload: { users: snapshotFor(viewer) } })
}

/** Круг видимости мог измениться (чат появился, состав, первое сообщение): свежий снимок тем, у кого он изменился. */
function refreshPresenceSnapshots(): void {
  for (const c of userConnections()) {
    if (contactsOf(c.userId!).join(',') !== c.contacts) sendPresenceSnapshot(c)
  }
}

/** Пользователь вошёл в сеть или вышел: `presence.changed` его соседям. false — статус не изменился. */
export function setPresence(userId: number, online: boolean): boolean {
  if (!setOnline(userId, online)) return false
  const payload = presenceUser(userId)
  for (const c of userConnections()) {
    if (contactsOf(c.userId!).includes(userId)) send(c, { type: 'presence.changed', payload })
  }
  return true
}

/** Принятые соединения гостей: токен и отправка кадра. */
function guestConnections(): Connection[] {
  return [...connections.values()].filter((c) => c.ready && c.guestToken !== null)
}

/** Кадр гостям с токеном `guestToken` (все, если не задан). */
export function sendToGuests(frame: ServerMessage, guestToken?: string): number {
  const targets = guestConnections().filter(
    (c) => guestToken === undefined || c.guestToken === guestToken,
  )
  for (const c of targets) send(c, frame)
  return targets.length
}

/**
 * Закрыть соединения гостей с токеном `guestToken` (все, если не задан) кодом `code`.
 * Кадр закрытия идёт после уже поставленных этим гостям кадров.
 */
export function closeGuests(code: number, reason = '', guestToken?: string): number {
  const targets = guestConnections().filter(
    (c) => guestToken === undefined || c.guestToken === guestToken,
  )
  for (const c of targets) close(c, code, reason)
  return targets.length
}

/** Звонки выданных сессий у подключённых гостей вкладки (кому сценарий шлёт `call.leave`). */
export function guestCallIds(): string[] {
  const ids = guestConnections().flatMap((c) => {
    const session = c.guestToken === null ? undefined : guests.session(c.guestToken)
    return session ? [session.callId] : []
  })
  return [...new Set(ids)]
}

export function connectionCount(): number {
  return connections.size
}

// ——— Факты шины → кадры ———

/** Подписывает сервер на шину; возвращает отписку (для HMR). */
export function listenBus(): () => void {
  const offs = [
    bus.on('message.created', ({ chatId, message }) => {
      for (const c of userConnections()) {
        const viewer = c.userId!
        if (!db.chat(viewer, chatId)) continue
        send(c, {
          type: 'message.new',
          payload: { message: wireMessage(withViewer(message, viewer)) },
        })
      }
      // Первое сообщение в личном чате открывает статусы друг друга.
      refreshPresenceSnapshots()
    }),
    bus.on('reaction.changed', ({ chatId, message }) => {
      for (const c of userConnections()) {
        const viewer = c.userId!
        if (!db.chat(viewer, chatId)) continue
        send(c, {
          type: 'message.reaction',
          payload: {
            chat_id: chatId,
            message_id: message.id,
            reactions: wireReactions(withViewer(message, viewer).reactions),
          },
        })
      }
    }),
    bus.on('chat.read', ({ chatId, userId, messageId }) => {
      for (const c of userConnections()) {
        if (!db.chat(c.userId!, chatId)) continue
        send(c, {
          type: 'chat.read',
          payload: { chat_id: chatId, user_id: userId, last_read_message_id: messageId },
        })
      }
    }),
    bus.on('chat.created', ({ chatId, userIds }) => {
      for (const c of userConnections()) {
        if (!userIds.includes(c.userId!)) continue
        const chat = db.chat(c.userId!, chatId)
        if (chat) send(c, { type: 'chat.created', payload: { chat: wireChat(chat) } })
      }
      refreshPresenceSnapshots()
    }),
    bus.on('chat.updated', ({ chatId }) => {
      for (const c of userConnections()) {
        const chat = db.chat(c.userId!, chatId)
        if (chat) send(c, { type: 'chat.updated', payload: { chat: wireChat(chat) } })
      }
      refreshPresenceSnapshots()
    }),
    bus.on('chat.removed', ({ chatId, userId }) => {
      // Ушедшему — chat.removed. Оставшимся участникам db сам шлёт `chat.updated`
      // (removeMember), он уже ушёл кадром выше — второй раз не дублируем.
      for (const c of userConnections()) {
        if (c.userId === userId) send(c, { type: 'chat.removed', payload: { chat_id: chatId } })
      }
      refreshPresenceSnapshots()
    }),
    bus.on('session.changed', ({ userId }) => {
      for (const c of [...connections.values()]) {
        if (c.path === '/ws' && c.userId !== null && c.userId !== userId) {
          close(c, 4401, 'session closed')
        }
      }
    }),
    bus.on('db.reset', () => {
      // Данные заменены — как рестарт сервера: обрыв, клиент переподключится и получит новый ready.
      resetPresence()
      closeAll(1006)
    }),
  ]
  return () => {
    for (const off of offs) off()
  }
}
