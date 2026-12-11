// Личные чаты и группы.

import type { Body, PathParams, Query } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

type ChatId = PathParams<'getChat'>['chat_id']

export const chats = {
  /** Мои чаты: по убыванию последнего сообщения, пустые сверху; курсорная пагинация. */
  list: endpoint(
    'listChats',
    (send) => (query?: Query<'listChats'>, opts?: RequestOptions) => send({ query }, opts),
  ),
  /** Существующий личный чат или новый (новый собеседник не видит до первого сообщения). */
  openDirect: endpoint(
    'openDirectChat',
    (send) => (body: Body<'openDirectChat'>, opts?: RequestOptions) => send({ body }, opts),
  ),
  /** Новая группа; создатель — владелец. */
  createGroup: endpoint(
    'createGroupChat',
    (send) => (body: Body<'createGroupChat'>, opts?: RequestOptions) => send({ body }, opts),
  ),
  get: endpoint(
    'getChat',
    (send) => (chatId: ChatId, opts?: RequestOptions) => send({ path: { chat_id: chatId } }, opts),
  ),
  /** Переименовать группу (только владелец). */
  update: endpoint(
    'updateChat',
    (send) => (chatId: ChatId, body: Body<'updateChat'>, opts?: RequestOptions) =>
      send({ path: { chat_id: chatId }, body }, opts),
  ),
}
