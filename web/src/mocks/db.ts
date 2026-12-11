// Хранилище подставного сервера: состояние в памяти поверх глубокой копии seed.
// Методы изменения сами сообщают о факте в шину (bus.ts). Наружу отдаются копии,
// чтобы внешний код не мог испортить состояние. Ошибочные входы — обычный Error
// с понятным текстом; в ошибки контракта их переводит слой REST.
//
// Данные живут до перезагрузки страницы, текущий пользователь — в sessionStorage
// (переживает перезагрузку). Модуль не трогает браузерные API при импорте, если их
// нет, поэтому его можно загружать и вне браузера.

import type { components } from '../api/generated/rest'
import { bus } from './bus'
import { extraLongHistory, seed } from './data/seed'
import type { SeedChat, SeedInvite, SeedUser } from './data/seed'

type S = components['schemas']

export type Scenario = 'default' | 'empty' | 'long-history'

const SESSION_KEY = 'stream.mock.session'

/** Сколько реплик добавляет сценарий `long-history` к «Книжному клубу». */
const LONG_HISTORY_EXTRA = 1000

interface State {
  users: SeedUser[]
  chats: SeedChat[]
  /** Все сообщения по возрастанию id. */
  messages: S['Message'][]
  invites: SeedInvite[]
  /** `${authorId}:${clientId}` → id сообщения (идемпотентность отправки). */
  clientIds: Map<string, number>
  nextMessageId: number
}

let state: State = load('default')
let sessionUserId: number | null = readSession()

function load(scenario: Scenario): State {
  const data = structuredClone(seed)
  let chats = data.chats
  let messages = data.messages
  if (scenario === 'empty') {
    chats = []
    messages = []
  } else if (scenario === 'long-history') {
    const last = messages.at(-1)
    if (last)
      messages = [...messages, ...extraLongHistory(LONG_HISTORY_EXTRA, last.id, last.created_at)]
  }
  const clientIds = new Map<string, number>()
  for (const m of messages) {
    if (m.client_id !== null) clientIds.set(`${m.author_id}:${m.client_id}`, m.id)
  }
  const maxId = messages.reduce((max, m) => Math.max(max, m.id), 0)
  return {
    users: data.users,
    chats,
    messages,
    invites: data.invites,
    clientIds,
    nextMessageId: Math.max(maxId, 1000) + 1,
  }
}

function storage(): Storage | undefined {
  try {
    return typeof sessionStorage === 'undefined' ? undefined : sessionStorage
  } catch {
    // Доступ к sessionStorage может быть запрещён настройками браузера.
    return undefined
  }
}

function readSession(): number | null {
  const raw = storage()?.getItem(SESSION_KEY)
  if (raw === null || raw === undefined) return null
  const id = Number(raw)
  return Number.isInteger(id) && seed.users.some((u) => u.user.id === id) ? id : null
}

function writeSession(userId: number | null): void {
  const s = storage()
  if (!s) return
  if (userId === null) s.removeItem(SESSION_KEY)
  else s.setItem(SESSION_KEY, String(userId))
}

function requireChat(chatId: number): SeedChat {
  const chat = state.chats.find((c) => c.id === chatId)
  if (!chat) throw new Error(`Чат ${chatId} не найден`)
  return chat
}

function requireMember(chat: SeedChat, userId: number): void {
  if (!chat.memberIds.includes(userId)) {
    throw new Error(`Пользователь ${userId} не участник чата ${chat.id}`)
  }
}

function requireMessage(messageId: number): S['Message'] {
  const message = state.messages.find((m) => m.id === messageId)
  if (!message) throw new Error(`Сообщение ${messageId} не найдено`)
  return message
}

function chatMessages(chatId: number): S['Message'][] {
  return state.messages.filter((m) => m.chat_id === chatId)
}

/** Пустой личный чат виден только создателю; остальное — всем участникам. */
function visibleTo(chat: SeedChat, viewerId: number): boolean {
  if (!chat.memberIds.includes(viewerId)) return false
  if (chat.type === 'direct' && viewerId !== chat.ownerId) {
    return state.messages.some((m) => m.chat_id === chat.id)
  }
  return true
}

function toChat(chat: SeedChat, viewerId: number): S['Chat'] {
  const messages = chatMessages(chat.id)
  const last = messages.at(-1)
  const myRead = chat.lastRead[viewerId] ?? 0
  const othersRead = chat.memberIds
    .filter((id) => id !== viewerId)
    .reduce((max, id) => Math.max(max, chat.lastRead[id] ?? 0), 0)
  let peer: S['User'] | null = null
  if (chat.type === 'direct') {
    const peerId = chat.memberIds.find((id) => id !== viewerId)
    const found = state.users.find((u) => u.user.id === peerId)
    peer = found ? { ...found.user } : null
  }
  return {
    id: chat.id,
    type: chat.type,
    title: chat.title,
    peer,
    owner_id: chat.ownerId,
    member_count: chat.memberIds.length,
    last_message: last ? withViewer(last, viewerId) : null,
    unread_count: messages.filter((m) => m.id > myRead && m.author_id !== viewerId).length,
    my_last_read_message_id: myRead,
    others_last_read_message_id: othersRead,
    // Звонков подставной сервер пока не ведёт.
    call: null,
    created_at: chat.createdAt,
  }
}

/** Нейтральная копия: `Reaction.mine` = false. */
function neutral(message: S['Message']): S['Message'] {
  const copy = structuredClone(message)
  for (const r of copy.reactions) r.mine = false
  return copy
}

/** Сообщение глазами зрителя: пересчитывает Reaction.mine (и прочие зависящие от зрителя поля, если есть). */
export function withViewer(message: S['Message'], viewerId: number): S['Message'] {
  const copy = structuredClone(message)
  for (const r of copy.reactions) r.mine = r.user_ids.includes(viewerId)
  return copy
}

export const db = {
  /** Заменяет данные свежей копией seed по сценарию; текущий пользователь сохраняется. */
  reset(scenario: Scenario = 'default'): void {
    state = load(scenario)
    bus.emit('db.reset', { scenario })
  },

  currentUserId(): number | null {
    return sessionUserId
  },

  setCurrentUser(userId: number | null): void {
    if (userId !== null && !state.users.some((u) => u.user.id === userId)) {
      throw new Error(`Пользователь ${userId} не найден`)
    }
    sessionUserId = userId
    writeSession(userId)
    bus.emit('session.changed', { userId })
  },

  users(): S['User'][] {
    return state.users.map((u) => ({ ...u.user }))
  },

  user(id: number): S['User'] | undefined {
    const found = state.users.find((u) => u.user.id === id)
    return found ? { ...found.user } : undefined
  },

  /**
   * Чаты зрителя по контракту `GET /api/chats`: по убыванию id последнего сообщения,
   * чаты без сообщений — сверху по убыванию даты создания.
   */
  chats(viewerId: number): S['Chat'][] {
    return state.chats
      .filter((c) => visibleTo(c, viewerId))
      .map((c) => toChat(c, viewerId))
      .sort((a, b) => {
        if (a.last_message === null && b.last_message === null) {
          return b.created_at.localeCompare(a.created_at) || b.id - a.id
        }
        if (a.last_message === null) return -1
        if (b.last_message === null) return 1
        return b.last_message.id - a.last_message.id
      })
  },

  /** Чат глазами зрителя; undefined, если чата нет или зритель его не видит. */
  chat(viewerId: number, chatId: number): S['Chat'] | undefined {
    const chat = state.chats.find((c) => c.id === chatId)
    return chat && visibleTo(chat, viewerId) ? toChat(chat, viewerId) : undefined
  },

  memberIds(chatId: number): number[] {
    return [...requireChat(chatId).memberIds]
  },

  /** Все сообщения чата по возрастанию id; с viewerId — `mine` пересчитан, без — нейтральные. */
  messages(chatId: number, viewerId?: number): S['Message'][] {
    requireChat(chatId)
    return chatMessages(chatId).map((m) =>
      viewerId === undefined ? neutral(m) : withViewer(m, viewerId),
    )
  },

  /**
   * Текстовое сообщение. Повтор `clientId` тем же автором в том же чате — прежнее
   * сообщение и `created: false` без события; в другом чате — ошибка (в REST —
   * `409 idempotency_conflict`). Длину и обрезку текста проверяет слой REST.
   */
  addMessage(
    chatId: number,
    authorId: number,
    text: string,
    opts: { replyToId?: number; clientId?: string } = {},
  ): { message: S['Message']; created: boolean } {
    const chat = requireChat(chatId)
    requireMember(chat, authorId)

    if (opts.clientId !== undefined) {
      const existingId = state.clientIds.get(`${authorId}:${opts.clientId}`)
      if (existingId !== undefined) {
        const existing = requireMessage(existingId)
        if (existing.chat_id !== chatId) {
          throw new Error(`client_id ${opts.clientId} уже использован в чате ${existing.chat_id}`)
        }
        return { message: neutral(existing), created: false }
      }
    }

    let replyTo: S['ReplyPreview'] | null = null
    if (opts.replyToId !== undefined) {
      const target = state.messages.find((m) => m.id === opts.replyToId)
      if (!target || target.chat_id !== chatId || target.kind !== 'text' || target.text === null) {
        throw new Error(`Ответить можно только на текстовое сообщение чата ${chatId}`)
      }
      replyTo = { id: target.id, author_id: target.author_id, text: target.text }
    }

    // Пустой личный чат был виден только создателю — первое сообщение открывает его собеседнику.
    const hiddenFrom =
      chat.type === 'direct' && chatMessages(chatId).length === 0
        ? chat.memberIds.filter((id) => id !== chat.ownerId)
        : []

    // Время растёт вместе с id: не раньше последнего сообщения, даже если оно «в будущем».
    const lastAt = Date.parse(state.messages.at(-1)?.created_at ?? '')
    const createdAt = Number.isNaN(lastAt) ? Date.now() : Math.max(Date.now(), lastAt + 1000)

    const message: S['Message'] = {
      id: state.nextMessageId++,
      chat_id: chatId,
      author_id: authorId,
      kind: 'text',
      text,
      reply_to: replyTo,
      system: null,
      reactions: [],
      client_id: opts.clientId ?? null,
      created_at: new Date(createdAt).toISOString(),
    }
    state.messages.push(message)
    if (opts.clientId !== undefined) state.clientIds.set(`${authorId}:${opts.clientId}`, message.id)

    if (hiddenFrom.length > 0) bus.emit('chat.created', { chatId, userIds: hiddenFrom })
    bus.emit('message.created', { chatId, message: neutral(message) })
    return { message: neutral(message), created: true }
  },

  /**
   * Одна реакция пользователя на сообщение: новая заменяет прежнюю, `null` снимает.
   * `reaction.changed` — только если реакции действительно изменились.
   * Возвращает нейтральное сообщение.
   */
  setReaction(messageId: number, userId: number, emoji: S['Emoji'] | null): S['Message'] {
    const message = requireMessage(messageId)
    requireMember(requireChat(message.chat_id), userId)
    if (message.kind === 'system') {
      throw new Error(`Сообщение ${messageId} системное, реакции на него не ставятся`)
    }

    const current = message.reactions.find((r) => r.user_ids.includes(userId))
    if ((current?.emoji ?? null) === emoji) return neutral(message)

    if (current) {
      current.user_ids = current.user_ids.filter((id) => id !== userId)
      current.count = current.user_ids.length
    }
    if (emoji !== null) {
      const group = message.reactions.find((r) => r.emoji === emoji)
      if (group) {
        group.user_ids.push(userId)
        group.count = group.user_ids.length
      } else {
        message.reactions.push({ emoji, count: 1, mine: false, user_ids: [userId] })
      }
    }
    message.reactions = message.reactions.filter((r) => r.count > 0)

    bus.emit('reaction.changed', { chatId: message.chat_id, message: neutral(message) })
    return neutral(message)
  },

  /** Сдвигает указатель прочтения только вперёд; `chat.read` — только при сдвиге. */
  markRead(chatId: number, userId: number, messageId: number): void {
    const chat = requireChat(chatId)
    requireMember(chat, userId)
    const message = requireMessage(messageId)
    if (message.chat_id !== chatId) {
      throw new Error(`Сообщение ${messageId} не из чата ${chatId}`)
    }
    if (messageId <= (chat.lastRead[userId] ?? 0)) return
    chat.lastRead[userId] = messageId
    bus.emit('chat.read', { chatId, userId, messageId })
  },
}
