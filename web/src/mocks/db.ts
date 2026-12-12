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
  /** userId → email (`Me.email`). */
  emails: Map<number, string | null>
  /** `${chatId}:${userId}` → когда вступил; нет записи — с создания чата. */
  joinedAt: Map<string, string>
  nextChatId: number
  nextInviteId: number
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
    emails: new Map(data.users.map((u) => [u.user.id, u.email ?? null])),
    joinedAt: new Map(),
    nextChatId: data.chats.reduce((max, c) => Math.max(max, c.id), 100) + 1,
    nextInviteId: data.invites.reduce((max, i) => Math.max(max, i.invite.id), 0) + 1,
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

/**
 * Удаляет группу целиком — как каскад от строки `chats` в базе: участники, сообщения
 * (реакции живут в них) и ключи идемпотентной отправки этих сообщений.
 */
function deleteGroup(chatId: number): void {
  const gone = new Set(chatMessages(chatId).map((m) => m.id))
  state.chats = state.chats.filter((c) => c.id !== chatId)
  state.messages = state.messages.filter((m) => m.chat_id !== chatId)
  for (const [key, id] of state.clientIds) if (gone.has(id)) state.clientIds.delete(key)
  for (const key of state.joinedAt.keys()) {
    if (key.startsWith(`${chatId}:`)) state.joinedAt.delete(key)
  }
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

/** Источник идущих звонков для `Chat.call`; подставной сервер звонков задаёт его сам. */
let callOf: (chatId: number) => S['CallSummary'] | null = () => null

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
    // Идущий звонок — из подставного сервера звонков (mocks/ws/calls.ts), общего для вкладок.
    call: callOf(chat.id),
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

// ——— Вспомогательное для групп, инвайтов и профиля (добавлено вместе с подставным REST) ———

function now(): string {
  return new Date().toISOString()
}

function requireUser(userId: number): SeedUser {
  const found = state.users.find((u) => u.user.id === userId)
  if (!found) throw new Error(`Пользователь ${userId} не найден`)
  return found
}

function requireGroupOwner(chat: SeedChat, actorId: number): void {
  if (chat.type !== 'group') throw new Error(`Чат ${chat.id} не группа`)
  if (chat.ownerId !== actorId)
    throw new Error(`Пользователь ${actorId} не владелец чата ${chat.id}`)
}

function toMe(u: SeedUser): S['Me'] {
  return { ...u.user, email: state.emails.get(u.user.id) ?? null }
}

/** Системное сообщение в конец чата (id растут, как при сериализованной вставке на сервере). */
function pushSystem(chat: SeedChat, authorId: number, system: S['SystemEvent']): S['Message'] {
  const message: S['Message'] = {
    id: state.nextMessageId++,
    chat_id: chat.id,
    author_id: authorId,
    kind: 'system',
    text: null,
    reply_to: null,
    system,
    reactions: [],
    client_id: null,
    created_at: nextMessageTime(),
  }
  state.messages.push(message)
  return message
}

/**
 * Время нового сообщения: растёт вместе с id — не раньше последнего сообщения
 * (+1 с), даже если оно «в будущем».
 */
function nextMessageTime(): string {
  const lastAt = Date.parse(state.messages.at(-1)?.created_at ?? '')
  const at = Number.isNaN(lastAt) ? Date.now() : Math.max(Date.now(), lastAt + 1000)
  return new Date(at).toISOString()
}

/** Случайная строка base64url — код инвайта. */
function randomCode(length = 16): string {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_'
  const bytes = crypto.getRandomValues(new Uint8Array(length))
  return Array.from(bytes, (b) => alphabet[b % 64]).join('')
}

export const db = {
  /** Заменяет данные свежей копией seed по сценарию; текущий пользователь сохраняется. */
  reset(scenario: Scenario = 'default'): void {
    state = load(scenario)
    bus.emit('db.reset', { scenario })
  },

  /** Откуда брать `Chat.call` (подставной сервер звонков, mocks/ws/calls.ts). */
  setCallSource(source: (chatId: number) => S['CallSummary'] | null): void {
    callOf = source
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
      created_at: nextMessageTime(),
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

  // ——— Добавлено вместе с подставным REST: профиль, инвайты, группы, участники ———

  /** Профиль с email (`Me`). */
  me(userId: number): S['Me'] | undefined {
    const found = state.users.find((u) => u.user.id === userId)
    return found ? toMe(found) : undefined
  },

  /** Пользователь по логину без учёта регистра. */
  userByLogin(login: string): S['User'] | undefined {
    const lower = login.toLowerCase()
    const found = state.users.find((u) => u.user.login === lower)
    return found ? { ...found.user } : undefined
  },

  /** Проверка логина (без учёта регистра) и пароля; undefined — неверно. */
  authenticate(login: string, password: string): S['Me'] | undefined {
    const lower = login.toLowerCase()
    const found = state.users.find((u) => u.user.login === lower && u.password === password)
    return found ? toMe(found) : undefined
  },

  /** Меняет имя и/или email; `email: null` удаляет. Проверки длин — в слое REST. */
  updateProfile(userId: number, patch: { name?: string; email?: string | null }): S['Me'] {
    const u = requireUser(userId)
    if (patch.name !== undefined) u.user.name = patch.name
    if (patch.email !== undefined) state.emails.set(userId, patch.email)
    return toMe(u)
  },

  /**
   * Регистрация по активному инвайту: новый пользователь, инвайт становится `used`.
   * Ошибка, если инвайт не активен или логин занят. Сессию не трогает.
   */
  registerUser(input: {
    inviteCode: string
    name: string
    login: string
    password: string
    email: string | null
  }): S['Me'] {
    const entry = state.invites.find((i) => i.invite.code === input.inviteCode)
    if (!entry || entry.invite.status !== 'active') {
      throw new Error(`Инвайт ${input.inviteCode} недействителен`)
    }
    const login = input.login.toLowerCase()
    if (state.users.some((u) => u.user.login === login)) throw new Error(`Логин ${login} занят`)
    const id = state.users.reduce((max, u) => Math.max(max, u.user.id), 0) + 1
    const created: SeedUser = { user: { id, login, name: input.name }, password: input.password }
    state.users.push(created)
    state.emails.set(id, input.email)
    entry.invite.status = 'used'
    entry.invite.used_by = { ...created.user }
    entry.invite.used_at = now()
    return toMe(created)
  },

  /** Неотозванные инвайты пользователя, новые первыми. */
  invites(ownerId: number): S['Invite'][] {
    return state.invites
      .filter((i) => i.ownerId === ownerId)
      .map((i) => structuredClone(i.invite))
      .sort((a, b) => b.created_at.localeCompare(a.created_at) || b.id - a.id)
  },

  /** Инвайт по коду (любой статус) и кто его создал. */
  inviteByCode(code: string): { invite: S['Invite']; ownerId: number } | undefined {
    const found = state.invites.find((i) => i.invite.code === code)
    return found ? { invite: structuredClone(found.invite), ownerId: found.ownerId } : undefined
  },

  /** Новый активный инвайт. Лимит активных проверяет слой REST. */
  createInvite(ownerId: number): S['Invite'] {
    requireUser(ownerId)
    const invite: S['Invite'] = {
      id: state.nextInviteId++,
      code: randomCode(),
      status: 'active',
      used_by: null,
      created_at: now(),
      used_at: null,
    }
    state.invites.push({ invite, ownerId })
    return structuredClone(invite)
  },

  /** Отзыв своего активного инвайта: он исчезает (отозванный неотличим от несуществующего). */
  revokeInvite(ownerId: number, inviteId: number): void {
    const index = state.invites.findIndex((i) => i.invite.id === inviteId && i.ownerId === ownerId)
    const entry = state.invites[index]
    if (!entry) throw new Error(`Инвайт ${inviteId} не найден`)
    if (entry.invite.status !== 'active') throw new Error(`Инвайт ${inviteId} уже использован`)
    state.invites.splice(index, 1)
  },

  /** Сообщение по id; с viewerId — глазами зрителя, без — нейтральное. */
  message(messageId: number, viewerId?: number): S['Message'] | undefined {
    const found = state.messages.find((m) => m.id === messageId)
    if (!found) return undefined
    return viewerId === undefined ? neutral(found) : withViewer(found, viewerId)
  },

  /** Сообщение, ранее отправленное автором с этим client_id (в любом чате). */
  messageByClientId(authorId: number, clientId: string): S['Message'] | undefined {
    const id = state.clientIds.get(`${authorId}:${clientId}`)
    return id === undefined ? undefined : neutral(requireMessage(id))
  },

  /**
   * Личный чат с собеседником: существующий (`created: false`) или новый. Новый пуст и
   * виден только создателю; `chat.created` — только ему (другим его вкладкам).
   */
  openDirectChat(userId: number, peerId: number): { chat: S['Chat']; created: boolean } {
    requireUser(userId)
    requireUser(peerId)
    if (userId === peerId) throw new Error('Личный чат с самим собой не создаётся')
    const existing = state.chats.find(
      (c) => c.type === 'direct' && c.memberIds.includes(userId) && c.memberIds.includes(peerId),
    )
    if (existing) return { chat: toChat(existing, userId), created: false }
    const chat: SeedChat = {
      id: state.nextChatId++,
      type: 'direct',
      title: null,
      ownerId: userId,
      createdAt: now(),
      memberIds: [userId, peerId],
      lastRead: { [userId]: 0, [peerId]: 0 },
    }
    state.chats.push(chat)
    bus.emit('chat.created', { chatId: chat.id, userIds: [userId] })
    return { chat: toChat(chat, userId), created: true }
  },

  /**
   * Группа: создатель — владелец, `memberIds` без него и без повторов. Пишет
   * `group_created` и (если есть участники) `members_added`; указатели прочтения всех —
   * на последнее из них. Шлёт `chat.created` всем участникам, `message.created` — нет.
   */
  createGroup(ownerId: number, title: string, memberIds: number[]): S['Chat'] {
    requireUser(ownerId)
    const others = [...new Set(memberIds)].filter((id) => id !== ownerId)
    others.forEach(requireUser)
    const chat: SeedChat = {
      id: state.nextChatId++,
      type: 'group',
      title,
      ownerId,
      createdAt: now(),
      memberIds: [ownerId, ...others],
      lastRead: {},
    }
    state.chats.push(chat)
    let last = pushSystem(chat, ownerId, { event: 'group_created' })
    if (others.length > 0) {
      last = pushSystem(chat, ownerId, { event: 'members_added', user_ids: others })
    }
    for (const id of chat.memberIds) chat.lastRead[id] = last.id
    bus.emit('chat.created', { chatId: chat.id, userIds: [...chat.memberIds] })
    return toChat(chat, ownerId)
  },

  /** Участники: владелец первым, остальные по имени. */
  members(chatId: number): S['Member'][] {
    const chat = requireChat(chatId)
    return chat.memberIds
      .map((id) => ({
        user: { ...requireUser(id).user },
        is_owner: id === chat.ownerId,
        joined_at: state.joinedAt.get(`${chatId}:${id}`) ?? chat.createdAt,
      }))
      .sort(
        (a, b) =>
          Number(b.is_owner) - Number(a.is_owner) || a.user.name.localeCompare(b.user.name, 'ru'),
      )
  },

  /**
   * Добавляет в группу (только владелец); уже состоящие пропускаются. Пишет
   * `members_added`, указатель прочтения новичков — на него. События: `message.created`,
   * `chat.created` новичкам, `chat.updated`. Возвращает id действительно добавленных.
   */
  addMembers(chatId: number, actorId: number, userIds: number[]): number[] {
    const chat = requireChat(chatId)
    requireGroupOwner(chat, actorId)
    const added = [...new Set(userIds)].filter((id) => !chat.memberIds.includes(id))
    added.forEach(requireUser)
    if (added.length === 0) return []
    chat.memberIds.push(...added)
    const message = pushSystem(chat, actorId, { event: 'members_added', user_ids: added })
    const joined = now()
    for (const id of added) {
      chat.lastRead[id] = message.id
      state.joinedAt.set(`${chatId}:${id}`, joined)
    }
    bus.emit('message.created', { chatId, message: neutral(message) })
    bus.emit('chat.created', { chatId, userIds: added })
    bus.emit('chat.updated', { chatId })
    return added
  },

  /**
   * `userId === actorId` — выход (`member_left`; владельцу нельзя, пока есть другие участники),
   * иначе удаление владельцем (`member_removed`). События: `message.created` (оставшимся),
   * `chat.updated`, `chat.removed` ушедшему. Выход владельца, оставшегося одним, удаляет группу
   * вместе с перепиской и реакциями — без системного сообщения, только `chat.removed`.
   */
  removeMember(chatId: number, actorId: number, userId: number): void {
    const chat = requireChat(chatId)
    if (chat.type !== 'group') throw new Error(`Чат ${chatId} не группа`)
    requireMember(chat, actorId)
    requireMember(chat, userId)
    if (userId === actorId) {
      if (chat.ownerId === actorId) {
        if (chat.memberIds.length > 1) {
          throw new Error('Владелец не может выйти, не передав группу')
        }
        deleteGroup(chatId)
        bus.emit('chat.removed', { chatId, userId })
        return
      }
    } else {
      requireGroupOwner(chat, actorId)
    }
    chat.memberIds = chat.memberIds.filter((id) => id !== userId)
    delete chat.lastRead[userId]
    state.joinedAt.delete(`${chatId}:${userId}`)
    const message = pushSystem(
      chat,
      actorId,
      userId === actorId ? { event: 'member_left' } : { event: 'member_removed', user_id: userId },
    )
    bus.emit('message.created', { chatId, message: neutral(message) })
    bus.emit('chat.updated', { chatId })
    bus.emit('chat.removed', { chatId, userId })
  },

  /** Переименование группы владельцем: `group_renamed`, `message.created`, `chat.updated`. */
  renameChat(chatId: number, actorId: number, title: string): S['Chat'] {
    const chat = requireChat(chatId)
    requireGroupOwner(chat, actorId)
    chat.title = title
    const message = pushSystem(chat, actorId, { event: 'group_renamed', title })
    bus.emit('message.created', { chatId, message: neutral(message) })
    bus.emit('chat.updated', { chatId })
    return toChat(chat, actorId)
  },

  /** Передача группы участнику: `owner_changed`, `message.created`, `chat.updated`. */
  transferOwnership(chatId: number, actorId: number, userId: number): S['Chat'] {
    const chat = requireChat(chatId)
    requireGroupOwner(chat, actorId)
    requireMember(chat, userId)
    chat.ownerId = userId
    const message = pushSystem(chat, actorId, { event: 'owner_changed', user_id: userId })
    bus.emit('message.created', { chatId, message: neutral(message) })
    bus.emit('chat.updated', { chatId })
    return toChat(chat, actorId)
  },
}
