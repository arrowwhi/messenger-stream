// История и отправка сообщений.

import type { Body, PathParams, Query } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'
import { createClientId } from './idempotency'

type ChatId = PathParams<'listMessages'>['chat_id']

type HistoryQuery = Query<'listMessages'>
type Cursor = 'before' | 'after' | 'around'

/** Курсоры `before | after | around` взаимоисключающие: в одном запросе — не больше одного. */
export type HistoryParams = Omit<HistoryQuery, Cursor> &
  {
    [C in Cursor]: Pick<HistoryQuery, C> & Partial<Record<Exclude<Cursor, C>, never>>
  }[Cursor]

/** Тело sendMessage, где `client_id` можно не передавать — тогда он создаётся сам. */
export type SendInput = Omit<Body<'sendMessage'>, 'client_id'> &
  Partial<Pick<Body<'sendMessage'>, 'client_id'>>

export const messages = {
  /**
   * Без курсора — последние `limit` (по умолчанию 50, максимум 100); `before` — старше,
   * `after` — новее, `around` — окно вокруг id. `items` по возрастанию id.
   */
  list: endpoint(
    'listMessages',
    (send) => (chatId: ChatId, query?: HistoryParams, opts?: RequestOptions) =>
      send({ path: { chat_id: chatId }, query }, opts),
  ),
  /**
   * Отправить текст. Без `client_id` он создаётся здесь; для повторов (withRetry) создайте
   * его заранее через createClientId и передавайте один и тот же: повтор вернёт то же
   * сообщение, а не дубль.
   */
  send: endpoint(
    'sendMessage',
    (send) => (chatId: ChatId, input: SendInput, opts?: RequestOptions) =>
      send(
        {
          path: { chat_id: chatId },
          body: { ...input, client_id: input.client_id ?? createClientId() },
        },
        opts,
      ),
  ),
}
