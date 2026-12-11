// Реакции: у пользователя на сообщение одна реакция, новая заменяет прежнюю.

import type { Body, PathParams } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

type MessageId = PathParams<'setReaction'>['message_id']

export const reactions = {
  /** Поставить или заменить; системное сообщение — 422 `message_is_system`. */
  set: endpoint(
    'setReaction',
    (send) => (messageId: MessageId, body: Body<'setReaction'>, opts?: RequestOptions) =>
      send({ path: { message_id: messageId }, body }, opts),
  ),
  /** Снять свою реакцию; идемпотентно. */
  remove: endpoint(
    'removeReaction',
    (send) => (messageId: MessageId, opts?: RequestOptions) =>
      send({ path: { message_id: messageId } }, opts),
  ),
}
