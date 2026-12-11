// Типы-помощники над сгенерированным контрактом (generated/rest.ts) и таблица маршрутов.
//
// Своих типов запросов и ответов клиент не заводит: всё выводится из `operations[K]`.
// Таблица ROUTES проверяется против `paths`: каждая запись обязана указывать на ту
// пару «путь + метод», где в контракте стоит именно эта операция, и ROUTES обязана
// покрывать все операции. После `make gen` новая, удалённая, переименованная или
// переехавшая операция ломает `npm run typecheck`.

import type { components, operations, paths } from './generated/rest'

/** Имя операции контракта (operationId). */
export type Op = keyof operations

/** Схемы контракта: `S['Message']`, `S['Chat']`… */
export type S = components['schemas']

export type Method = 'get' | 'put' | 'post' | 'delete' | 'patch'

type Params<K extends Op> = operations[K]['parameters']

/** Параметры пути операции; never, если их нет. */
export type PathParams<K extends Op> = NonNullable<Params<K>['path']>

/** Параметры строки запроса; never, если их нет. */
export type Query<K extends Op> = NonNullable<Params<K>['query']>

/** Тело запроса (application/json); never, если тела нет. */
export type Body<K extends Op> = JsonOf<NonNullable<operations[K]['requestBody']>>

// Распределяется по объединению, поэтому never (тела нет) даёт never, а не unknown.
type JsonOf<T> = T extends { content: { 'application/json': infer B } } ? B : never

type Responses<K extends Op> = operations[K]['responses']

/** Коды успешных ответов, которые встречаются в контракте. */
export type SuccessStatus = 200 | 201 | 202 | 204

/** Успешные статусы операции. */
export type OkStatus<K extends Op> = Extract<keyof Responses<K>, SuccessStatus>

/** Тело ответа с данным статусом; undefined — тела нет (204). */
export type ResponseBody<K extends Op, C extends OkStatus<K>> = Responses<K>[C] extends {
  content: { 'application/json': infer B }
}
  ? B
  : undefined

/** Результат операции: объединение тел всех 2xx-ответов; 204 → void. */
export type Result<K extends Op> = {
  [C in OkStatus<K>]: ResponseBody<K, C> extends undefined ? void : ResponseBody<K, C>
}[OkStatus<K>]

/** Аргументы вызова операции: только те части, которые у неё есть в контракте. */
export type CallArgs<K extends Op> = ([PathParams<K>] extends [never]
  ? { path?: never }
  : { path: PathParams<K> }) &
  ([Query<K>] extends [never]
    ? { query?: never }
    : object extends Query<K>
      ? { query?: Query<K> }
      : { query: Query<K> }) &
  ([Body<K>] extends [never] ? { body?: never } : { body: Body<K> })

// Точное равенство типов (а не взаимная совместимость): операции с похожей формой не путаются.
type Equals<A, B> =
  (<T>() => T extends A ? 1 : 2) extends <T>() => T extends B ? 1 : 2 ? true : false

/**
 * Все пары «путь + метод», где в контракте стоит именно операция K.
 * Если операция переехала или сменила метод, прежняя запись ROUTES перестаёт подходить.
 */
export type RouteOf<K extends Op> = {
  [P in keyof paths]: {
    [M in Method]: Equals<paths[P][M], operations[K]> extends true ? { method: M; path: P } : never
  }[Method]
}[keyof paths]

/** Где живёт каждая операция. Порядок — как в api/openapi.yaml. */
export const ROUTES = {
  register: { method: 'post', path: '/api/auth/register' },
  login: { method: 'post', path: '/api/auth/login' },
  logout: { method: 'post', path: '/api/auth/logout' },
  getMe: { method: 'get', path: '/api/me' },
  updateMe: { method: 'patch', path: '/api/me' },
  listInvites: { method: 'get', path: '/api/invites' },
  createInvite: { method: 'post', path: '/api/invites' },
  getInvitePreview: { method: 'get', path: '/api/invites/by-code/{code}' },
  revokeInvite: { method: 'delete', path: '/api/invites/{invite_id}' },
  searchUsers: { method: 'get', path: '/api/users' },
  listChats: { method: 'get', path: '/api/chats' },
  openDirectChat: { method: 'post', path: '/api/chats/direct' },
  createGroupChat: { method: 'post', path: '/api/chats/group' },
  getChat: { method: 'get', path: '/api/chats/{chat_id}' },
  updateChat: { method: 'patch', path: '/api/chats/{chat_id}' },
  listMembers: { method: 'get', path: '/api/chats/{chat_id}/members' },
  addMembers: { method: 'post', path: '/api/chats/{chat_id}/members' },
  removeMember: { method: 'delete', path: '/api/chats/{chat_id}/members/{user_id}' },
  transferOwnership: { method: 'post', path: '/api/chats/{chat_id}/owner' },
  listMessages: { method: 'get', path: '/api/chats/{chat_id}/messages' },
  sendMessage: { method: 'post', path: '/api/chats/{chat_id}/messages' },
  markRead: { method: 'post', path: '/api/chats/{chat_id}/read' },
  setReaction: { method: 'put', path: '/api/messages/{message_id}/reaction' },
  removeReaction: { method: 'delete', path: '/api/messages/{message_id}/reaction' },
  getIceServers: { method: 'get', path: '/api/calls/ice' },
  getGuestLink: { method: 'get', path: '/api/chats/{chat_id}/call/guest-link' },
  createGuestLink: { method: 'post', path: '/api/chats/{chat_id}/call/guest-link' },
  revokeGuestLink: { method: 'delete', path: '/api/chats/{chat_id}/call/guest-link' },
  getGuestLinkPreview: { method: 'get', path: '/api/guest/{token}' },
  createGuestSession: { method: 'post', path: '/api/guest/{token}/session' },
} as const satisfies { [K in Op]: RouteOf<K> }
