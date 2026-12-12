// Обработчики подставного REST: по одному на каждую операцию контракта. Получают
// разобранные параметры типов контракта, возвращают один из 2xx-ответов операции или
// бросают MockHttpError. Данные — только через db (он же шлёт факты в шину).
//
// Забытая или лишняя операция и неверная форма ответа ломают typecheck: тип `handlers`
// — `{ [K in Op]: Handler<K> }`, ответ — объединение 2xx-ответов `operations[K]`.

import type { Body, Op, OkStatus, PathParams, Query, ResponseBody, S } from '../../api/contract'
import type { FieldErrors } from '../../api/errors'
import { onControlsReset, STATUS_BY_CODE } from '../controls'
import { db, withViewer } from '../db'
import { guests } from '../guests'

type ErrorCode = S['ErrorCode']

/** Ошибка в формате контракта; транспорт превращает её в ответ `{error: {...}}`. */
export class MockHttpError extends Error {
  readonly status: number
  readonly code: ErrorCode
  readonly fields?: FieldErrors
  readonly retryAfter?: number

  constructor(
    status: number,
    code: ErrorCode,
    message: string,
    fields?: FieldErrors,
    retryAfter?: number,
  ) {
    super(message)
    this.status = status
    this.code = code
    if (fields) this.fields = fields
    if (retryAfter !== undefined) this.retryAfter = retryAfter
  }
}

/** Разобранный запрос операции K. */
export interface MockRequest<K extends Op> {
  path: [PathParams<K>] extends [never] ? Record<string, never> : PathParams<K>
  query: [Query<K>] extends [never] ? Record<string, never> : Query<K>
  body: [Body<K>] extends [never] ? undefined : Body<K>
  /** Текущий пользователь подставного мира (`db.currentUserId()`); null — не вошёл. */
  userId: number | null
  /** Токен из `Authorization: Bearer`. */
  bearer: string | null
}

/** Один из 2xx-ответов операции: статус и тело ровно этого статуса (у 204 тела нет). */
export type MockResponse<K extends Op> = {
  [C in OkStatus<K>]: ResponseBody<K, C> extends undefined
    ? { status: C }
    : { status: C; body: ResponseBody<K, C> }
}[OkStatus<K>]

export type Handler<K extends Op> = (req: MockRequest<K>) => MockResponse<K>

/** Операции без cookie-сессии (`security: []` в контракте). */
export const PUBLIC_OPS: ReadonlySet<Op> = new Set<Op>([
  'register',
  'login',
  'getInvitePreview',
  'getGuestLinkPreview',
  'createGuestSession',
])

// ——— Помощники ———

const MESSAGES: Partial<Record<ErrorCode, string>> = {
  bad_request: 'Некорректный запрос.',
  unauthorized: 'Нужно войти.',
  invalid_credentials: 'Неверный логин или пароль.',
  forbidden: 'Это может сделать только владелец группы.',
  not_in_call: 'Вы не в звонке.',
  not_found: 'Не найдено.',
  invite_invalid: 'Приглашение недействительно.',
  guest_link_invalid: 'Ссылка не работает.',
  login_taken: 'Логин занят.',
  invite_used: 'Приглашение уже использовано.',
  invite_limit: 'Активных приглашений не может быть больше 20.',
  owner_must_transfer: 'Чтобы покинуть группу, сначала передайте её другому участнику.',
  idempotency_conflict: 'Этот client_id уже использован в другом чате.',
  validation_failed: 'Проверьте поля.',
  group_only: 'Это можно сделать только в группе.',
  message_is_system: 'На системное сообщение нельзя поставить реакцию.',
  rate_limited: 'Слишком много попыток. Попробуйте позже.',
  room_full: 'В звонке уже 5 человек.',
  internal: 'Что-то пошло не так. Попробуйте ещё раз.',
}

export function httpError(code: ErrorCode, fields?: FieldErrors, retryAfter?: number) {
  return new MockHttpError(
    STATUS_BY_CODE[code],
    code,
    MESSAGES[code] ?? 'Ошибка.',
    fields,
    retryAfter,
  )
}

function uid(req: { userId: number | null }): number {
  if (req.userId === null) throw httpError('unauthorized')
  return req.userId
}

/** Чат, видимый пользователю; иначе 404 (чужой неотличим от несуществующего). */
function visibleChat(userId: number, chatId: number): S['Chat'] {
  const chat = db.chat(userId, chatId)
  if (!chat) throw httpError('not_found')
  return chat
}

function requireGroup(chat: S['Chat']): void {
  if (chat.type !== 'group') throw httpError('group_only')
}

function requireOwner(chat: S['Chat'], userId: number): void {
  if (chat.owner_id !== userId) throw httpError('forbidden')
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

/** Тело должно быть объектом; иначе 400. */
function requireBody(body: unknown): void {
  if (!isObject(body)) throw httpError('bad_request')
}

/** Длина строки в символах Unicode после обрезки крайних пробелов. */
function trimmed(value: unknown): string | undefined {
  return typeof value === 'string' ? value.trim() : undefined
}

function length(s: string): number {
  return [...s].length
}

/** Проверка длины строки; код поля или undefined. */
function checkLength(
  value: string | undefined,
  min: number,
  max: number,
): S['FieldErrorCode'] | undefined {
  if (value === undefined || value === '') return min > 0 ? 'required' : undefined
  if (length(value) < min) return 'too_short'
  if (length(value) > max) return 'too_long'
  return undefined
}

function throwIfFields(fields: FieldErrors): void {
  if (Object.keys(fields).length > 0) throw httpError('validation_failed', fields)
}

function isIdList(v: unknown): v is number[] {
  return Array.isArray(v) && v.every((x) => Number.isInteger(x) && x >= 1)
}

const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

const EMOJI = ['👍', '❤️', '😂', '😮', '😢', '🔥'] as const satisfies readonly S['Emoji'][]
// Набор эмодзи должен совпадать с контрактом: новый эмодзи в схеме ломает typecheck здесь.
type AssertNone<T extends never> = T
export type MissingEmoji = AssertNone<Exclude<S['Emoji'], (typeof EMOJI)[number]>>

/** Размер страницы: по умолчанию 50, допустимо 1–100. */
function pageLimit(limit: number | undefined): number {
  if (limit === undefined) return 50
  if (!Number.isInteger(limit) || limit < 1 || limit > 100) throw httpError('bad_request')
  return limit
}

/** Курсорная страница: курсор — смещение, непрозрачное для клиента. */
function paginate<T>(
  all: T[],
  query: { limit?: number; cursor?: string },
): { items: T[]; next_cursor: string | null } {
  const limit = pageLimit(query.limit)
  let offset = 0
  if (query.cursor !== undefined) {
    const m = /^o(\d+)$/.exec(query.cursor)
    if (!m) throw httpError('bad_request')
    offset = Number(m[1])
  }
  const items = all.slice(offset, offset + limit)
  const next = offset + limit
  return { items, next_cursor: next < all.length ? `o${next}` : null }
}

// Лимиты частоты: скользящее окно по ключу.
const hits = new Map<string, number[]>()
// Сброс переключателей и смена сценария начинают «с чистого листа» и для лимитов.
onControlsReset(() => hits.clear())
// …и для гостевых ссылок: отозванные и закончившиеся снова работают.
onControlsReset(() => guests.reset())

/** Проверяет лимит `max` событий за `windowMs`; при превышении — 429 с retry_after. */
function rateLimit(key: string, max: number, windowMs: number, record = true): void {
  const now = Date.now()
  const recent = (hits.get(key) ?? []).filter((t) => now - t < windowMs)
  if (recent.length >= max) {
    const retryAfter = Math.max(1, Math.ceil((recent[0]! + windowMs - now) / 1000))
    hits.set(key, recent)
    throw httpError('rate_limited', undefined, retryAfter)
  }
  if (record) recent.push(now)
  hits.set(key, recent)
}

function forgetHits(key: string): void {
  hits.delete(key)
}

// ——— Обработчики ———

export const handlers: { [K in Op]: Handler<K> } = {
  register({ body }) {
    requireBody(body)
    const name = trimmed(body.name)
    const login = typeof body.login === 'string' ? body.login : undefined
    const password = typeof body.password === 'string' ? body.password : undefined
    const email = body.email === null || body.email === undefined ? null : trimmed(body.email)
    const fields: FieldErrors = {}
    const nameError = checkLength(name, 1, 64)
    if (nameError) fields.name = nameError
    if (login === undefined || login === '') fields.login = 'required'
    else if (length(login) < 3) fields.login = 'too_short'
    else if (length(login) > 32) fields.login = 'too_long'
    else if (!/^[A-Za-z0-9_]+$/.test(login)) fields.login = 'invalid_format'
    if (password === undefined || password === '') fields.password = 'required'
    else if (length(password) < 8) fields.password = 'too_short'
    else if (new TextEncoder().encode(password).length > 72) fields.password = 'too_long'
    if (email === undefined) fields.email = 'invalid_format'
    else if (email !== null && email !== '') {
      if (email.length > 254) fields.email = 'too_long'
      else if (!EMAIL_RE.test(email)) fields.email = 'invalid_format'
    }
    throwIfFields(fields)

    const invite = db.inviteByCode(String(body.invite_code))
    if (!invite || invite.invite.status !== 'active') throw httpError('invite_invalid')
    if (db.userByLogin(login!)) throw httpError('login_taken', { login: 'taken' })

    const me = db.registerUser({
      inviteCode: invite.invite.code,
      name: name!,
      login: login!,
      password: password!,
      email: email === '' ? null : (email ?? null),
    })
    db.setCurrentUser(me.id)
    return { status: 201, body: me }
  },

  login({ body }) {
    requireBody(body)
    if (typeof body.login !== 'string' || typeof body.password !== 'string') {
      throw httpError('bad_request')
    }
    // 5 неудачных попыток в минуту на логин (IP в подставном мире один).
    const key = `login:${body.login.toLowerCase()}`
    rateLimit(key, 5, 60_000, false)
    const me = db.authenticate(body.login, body.password)
    if (!me) {
      rateLimit(key, Infinity, 60_000)
      throw httpError('invalid_credentials')
    }
    forgetHits(key)
    db.setCurrentUser(me.id)
    return { status: 200, body: me }
  },

  logout(req) {
    uid(req)
    db.setCurrentUser(null)
    return { status: 204 }
  },

  getMe(req) {
    const me = db.me(uid(req))
    if (!me) throw httpError('unauthorized')
    return { status: 200, body: me }
  },

  updateMe(req) {
    const userId = uid(req)
    const { body } = req
    requireBody(body)
    if (body.name === undefined && body.email === undefined) throw httpError('bad_request')
    const fields: FieldErrors = {}
    const name = body.name === undefined ? undefined : trimmed(body.name)
    if (body.name !== undefined) {
      const err = checkLength(name, 1, 64)
      if (err) fields.name = err
    }
    const email = body.email === undefined ? undefined : trimmed(body.email)
    if (body.email !== undefined) {
      if (email === undefined) fields.email = 'invalid_format'
      else if (email.length > 254) fields.email = 'too_long'
      else if (email !== '' && !EMAIL_RE.test(email)) fields.email = 'invalid_format'
    }
    throwIfFields(fields)
    const me = db.updateProfile(userId, {
      name,
      email: email === undefined ? undefined : email === '' ? null : email,
    })
    return { status: 200, body: me }
  },

  listInvites(req) {
    return { status: 200, body: paginate(db.invites(uid(req)), req.query) }
  },

  createInvite(req) {
    const userId = uid(req)
    const active = db.invites(userId).filter((i) => i.status === 'active').length
    if (active >= 20) throw httpError('invite_limit')
    return { status: 201, body: db.createInvite(userId) }
  },

  getInvitePreview({ path }) {
    const found = db.inviteByCode(path.code)
    const inviter = found && found.invite.status === 'active' ? db.user(found.ownerId) : undefined
    if (!inviter) throw httpError('invite_invalid')
    return { status: 200, body: { inviter_name: inviter.name } }
  },

  revokeInvite(req) {
    const userId = uid(req)
    const invite = db.invites(userId).find((i) => i.id === req.path.invite_id)
    if (!invite) throw httpError('not_found')
    if (invite.status === 'used') throw httpError('invite_used')
    db.revokeInvite(userId, invite.id)
    return { status: 204 }
  },

  searchUsers(req) {
    const userId = uid(req)
    const { q, ids, cursor, limit } = req.query
    if (ids !== undefined) {
      if (q !== undefined || cursor !== undefined) throw httpError('bad_request')
      if (!isIdList(ids) || ids.length === 0 || ids.length > 100) throw httpError('bad_request')
      const items = ids.map((id) => db.user(id)).filter((u) => u !== undefined)
      return { status: 200, body: { items, next_cursor: null } }
    }
    const needle = q?.trim().toLowerCase() ?? ''
    if (length(needle) > 64) throw httpError('bad_request')
    const all = db
      .users()
      .filter((u) => u.id !== userId)
      .filter(
        (u) =>
          needle === '' ||
          u.name.toLowerCase().includes(needle) ||
          u.login.toLowerCase().includes(needle),
      )
      .sort((a, b) => a.name.localeCompare(b.name, 'ru') || a.id - b.id)
    return { status: 200, body: paginate(all, { cursor, limit }) }
  },

  listChats(req) {
    return { status: 200, body: paginate(db.chats(uid(req)), req.query) }
  },

  openDirectChat(req) {
    const userId = uid(req)
    const { body } = req
    requireBody(body)
    if (!Number.isInteger(body.user_id) || body.user_id < 1) throw httpError('bad_request')
    if (body.user_id === userId) throw httpError('validation_failed', { user_id: 'self' })
    if (!db.user(body.user_id)) throw httpError('not_found')
    const { chat, created } = db.openDirectChat(userId, body.user_id)
    return created ? { status: 201, body: chat } : { status: 200, body: chat }
  },

  createGroupChat(req) {
    const userId = uid(req)
    const { body } = req
    requireBody(body)
    if (!Array.isArray(body.member_ids) || !body.member_ids.every(Number.isInteger)) {
      throw httpError('bad_request')
    }
    const title = trimmed(body.title)
    const fields: FieldErrors = {}
    const titleError = checkLength(title, 1, 64)
    if (titleError) fields.title = titleError
    if (body.member_ids.some((id) => !db.user(id))) fields.member_ids = 'not_found'
    throwIfFields(fields)
    return { status: 201, body: db.createGroup(userId, title!, body.member_ids) }
  },

  getChat(req) {
    return { status: 200, body: visibleChat(uid(req), req.path.chat_id) }
  },

  updateChat(req) {
    const userId = uid(req)
    const chat = visibleChat(userId, req.path.chat_id)
    requireBody(req.body)
    requireGroup(chat)
    requireOwner(chat, userId)
    const title = trimmed(req.body.title)
    const titleError = checkLength(title, 1, 64)
    if (titleError) throw httpError('validation_failed', { title: titleError })
    return { status: 200, body: db.renameChat(chat.id, userId, title!) }
  },

  listMembers(req) {
    const chat = visibleChat(uid(req), req.path.chat_id)
    return { status: 200, body: { items: db.members(chat.id) } }
  },

  addMembers(req) {
    const userId = uid(req)
    const chat = visibleChat(userId, req.path.chat_id)
    const { body } = req
    requireBody(body)
    if (!Array.isArray(body.user_ids) || !body.user_ids.every(Number.isInteger)) {
      throw httpError('bad_request')
    }
    requireGroup(chat)
    requireOwner(chat, userId)
    if (body.user_ids.length === 0) throw httpError('validation_failed', { user_ids: 'required' })
    if (body.user_ids.some((id) => !db.user(id))) {
      throw httpError('validation_failed', { user_ids: 'not_found' })
    }
    db.addMembers(chat.id, userId, body.user_ids)
    return { status: 200, body: { items: db.members(chat.id) } }
  },

  removeMember(req) {
    const userId = uid(req)
    const chat = visibleChat(userId, req.path.chat_id)
    const target = req.path.user_id
    requireGroup(chat)
    if (target === userId) {
      if (chat.owner_id === userId) throw httpError('owner_must_transfer')
    } else {
      requireOwner(chat, userId)
      if (!db.memberIds(chat.id).includes(target)) throw httpError('not_found')
    }
    db.removeMember(chat.id, userId, target)
    return { status: 204 }
  },

  transferOwnership(req) {
    const userId = uid(req)
    const chat = visibleChat(userId, req.path.chat_id)
    const { body } = req
    requireBody(body)
    if (!Number.isInteger(body.user_id)) throw httpError('bad_request')
    requireGroup(chat)
    requireOwner(chat, userId)
    if (body.user_id === userId) throw httpError('validation_failed', { user_id: 'self' })
    if (!db.memberIds(chat.id).includes(body.user_id)) {
      throw httpError('validation_failed', { user_id: 'not_member' })
    }
    return { status: 200, body: db.transferOwnership(chat.id, userId, body.user_id) }
  },

  listMessages(req) {
    const userId = uid(req)
    const chat = visibleChat(userId, req.path.chat_id)
    const { before, after, around } = req.query
    const cursors = [before, after, around].filter((v) => v !== undefined)
    if (cursors.length > 1) throw httpError('bad_request')
    for (const v of cursors) if (!Number.isInteger(v) || v < 0) throw httpError('bad_request')
    const limit = pageLimit(req.query.limit)

    const all = db.messages(chat.id, userId)
    let items: S['Message'][]
    if (before !== undefined) {
      items = all.filter((m) => m.id < before).slice(-limit)
    } else if (after !== undefined) {
      items = all.filter((m) => m.id > after).slice(0, limit)
    } else if (around !== undefined) {
      // Половина до (включая сам id), половина после; недостающее добирается с другой стороны.
      const upTo = all.filter((m) => m.id <= around)
      const rest = all.filter((m) => m.id > around)
      const half = Math.ceil(limit / 2)
      const headCount = Math.min(upTo.length, Math.max(half, limit - rest.length))
      items = [...upTo.slice(upTo.length - headCount), ...rest.slice(0, limit - headCount)]
    } else {
      items = all.slice(-limit)
    }

    const first = items[0]
    const last = items.at(-1)
    let hasBefore: boolean
    let hasAfter: boolean
    if (first && last) {
      hasBefore = all.some((m) => m.id < first.id)
      hasAfter = all.some((m) => m.id > last.id)
    } else if (before !== undefined) {
      hasBefore = false
      hasAfter = all.some((m) => m.id >= before)
    } else if (after !== undefined) {
      hasBefore = all.some((m) => m.id <= after)
      hasAfter = false
    } else {
      hasBefore = false
      hasAfter = false
    }
    return {
      status: 200,
      body: { items, has_more_before: hasBefore, has_more_after: hasAfter },
    }
  },

  sendMessage(req) {
    const userId = uid(req)
    const chat = visibleChat(userId, req.path.chat_id)
    const { body } = req
    requireBody(body)
    if (typeof body.client_id !== 'string' || typeof body.text !== 'string') {
      throw httpError('bad_request')
    }
    if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(body.client_id)) {
      throw httpError('validation_failed', { client_id: 'invalid_format' })
    }

    // Повтор с тем же client_id — то же сообщение и 200, без проверок текста и лимита.
    const existing = db.messageByClientId(userId, body.client_id)
    if (existing) {
      if (existing.chat_id !== chat.id) throw httpError('idempotency_conflict')
      return { status: 200, body: withViewer(existing, userId) }
    }

    const text = body.text.trim()
    const fields: FieldErrors = {}
    const textError = checkLength(text, 1, 4000)
    if (textError) fields.text = textError
    if (body.reply_to_id !== undefined) {
      const target = db.message(body.reply_to_id)
      if (!target || target.chat_id !== chat.id || target.kind !== 'text') {
        fields.reply_to_id = 'not_found'
      }
    }
    throwIfFields(fields)
    rateLimit(`send:${userId}`, 30, 10_000)

    const { message } = db.addMessage(chat.id, userId, text, {
      clientId: body.client_id,
      replyToId: body.reply_to_id,
    })
    return { status: 201, body: withViewer(message, userId) }
  },

  markRead(req) {
    const userId = uid(req)
    const chat = visibleChat(userId, req.path.chat_id)
    requireBody(req.body)
    const messageId = req.body.message_id
    if (!Number.isInteger(messageId)) throw httpError('bad_request')
    const target = db.message(messageId)
    if (!target || target.chat_id !== chat.id) {
      throw httpError('validation_failed', { message_id: 'not_found' })
    }
    db.markRead(chat.id, userId, messageId)
    return { status: 204 }
  },

  setReaction(req) {
    const userId = uid(req)
    const message = db.message(req.path.message_id, userId)
    if (!message) throw httpError('not_found')
    visibleChat(userId, message.chat_id)
    requireBody(req.body)
    const { emoji } = req.body
    if (!(EMOJI as readonly string[]).includes(emoji)) {
      throw httpError('validation_failed', { emoji: 'invalid' })
    }
    if (message.kind === 'system') throw httpError('message_is_system')
    const updated = withViewer(db.setReaction(message.id, userId, emoji), userId)
    return {
      status: 200,
      body: { chat_id: updated.chat_id, message_id: updated.id, reactions: updated.reactions },
    }
  },

  removeReaction(req) {
    const userId = uid(req)
    const message = db.message(req.path.message_id, userId)
    if (!message) throw httpError('not_found')
    visibleChat(userId, message.chat_id)
    const updated =
      message.kind === 'system'
        ? message
        : withViewer(db.setReaction(message.id, userId, null), userId)
    return {
      status: 200,
      body: { chat_id: updated.chat_id, message_id: updated.id, reactions: updated.reactions },
    }
  },

  getIceServers(req) {
    // Пользователь по cookie или гость по Bearer. Гостевые токены подставной мир не
    // выдаёт (звонков нет), поэтому любой непустой Bearer считается действующим.
    const who = req.userId ?? (req.bearer ? 0 : null)
    if (who === null) throw httpError('unauthorized')
    const ttl = 6 * 60 * 60
    const expires = Math.floor(Date.now() / 1000) + ttl
    return {
      status: 200,
      body: {
        ice_servers: [
          { urls: ['stun:turn.mock.invalid:3478'] },
          {
            urls: ['turn:turn.mock.invalid:3478?transport=udp', 'turns:turn.mock.invalid:5349'],
            username: `${expires}:${who}`,
            credential: 'bW9jay1jcmVkZW50aWFs',
          },
        ],
        ttl,
      },
    }
  },

  // Звонков подставной мир не ведёт: пользователь никогда не «в звонке», поэтому
  // операции гостевой ссылки отвечают так, как контракт велит при отсутствии звонка.
  getGuestLink(req) {
    visibleChat(uid(req), req.path.chat_id)
    throw httpError('not_in_call')
  },

  createGuestLink(req) {
    visibleChat(uid(req), req.path.chat_id)
    throw httpError('not_in_call')
  },

  revokeGuestLink(req) {
    visibleChat(uid(req), req.path.chat_id)
    throw httpError('not_in_call')
  },

  // Гостевые ссылки — mocks/guests.ts: demo, full, busy, revoked, ended (см. web/API.md).
  getGuestLinkPreview(req) {
    const result = guests.preview(req.path.token)
    if (!result.ok) throw httpError('guest_link_invalid')
    return { status: 200, body: result.preview }
  },

  createGuestSession(req) {
    requireBody(req.body)
    // 10 попыток в минуту на IP (IP в подставном мире один).
    rateLimit('guest-session', 10, 60_000)
    const name = trimmed(req.body.name)
    const code = checkLength(name, 1, 32)
    if (code) throw httpError('validation_failed', { name: code })
    const result = guests.createSession(req.path.token, name!)
    if (!result.ok) {
      throw httpError(result.reason === 'room_full' ? 'room_full' : 'guest_link_invalid')
    }
    return { status: 201, body: result.session }
  },
}
