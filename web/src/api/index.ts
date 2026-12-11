// Единая точка входа клиента REST: `import { api } from '../api'`.
//
// По функции на каждую операцию контракта; последний аргумент — `{ signal, guestToken }`.
// Памятка для авторов экранов — web/API.md.

import { auth } from './auth'
import { calls } from './calls'
import { chats } from './chats'
import type { Op } from './contract'
import type { OpsOf } from './endpoint'
import { guest } from './guest'
import { invites } from './invites'
import { me } from './me'
import { members } from './members'
import { messages } from './messages'
import { reactions } from './reactions'
import { read } from './read'
import { users } from './users'

export const api = {
  auth,
  me,
  invites,
  users,
  chats,
  members,
  messages,
  reactions,
  read,
  calls,
  guest,
}

/**
 * Проверка полноты: каждая операция контракта обёрнута функцией `api.*`. Забытая (или
 * новая после `make gen`) операция ломает typecheck с её именем в тексте ошибки.
 */
type AssertNone<T extends never> = T
export type ApiMissingOperations = AssertNone<Exclude<Op, OpsOf<typeof api>>>

export type { Body, Op, PathParams, Query, Result, S } from './contract'
export { ApiError, fieldErrors, isAborted, isApiError } from './errors'
export type { ApiErrorCode, FieldErrors } from './errors'
export { DEFAULT_TIMEOUT_MS, lastRequestSeq, onUnauthorized } from './http'
export type { RequestOptions, UnauthorizedInfo } from './http'
export { createClientId, withRetry } from './idempotency'
export type { RetryOptions } from './idempotency'
export { collectAll, historyEdges, makePager, mergeById } from './pagination'
export type { CursorPage, HistoryEdges, Pager } from './pagination'
export type { HistoryParams, SendInput } from './messages'
