// Указатель «прочитано».

import type { Body, PathParams } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

export const read = {
  /** Сдвинуть мой указатель до `message_id`; меньшее значение ничего не меняет. */
  mark: endpoint(
    'markRead',
    (send) =>
      (chatId: PathParams<'markRead'>['chat_id'], body: Body<'markRead'>, opts?: RequestOptions) =>
        send({ path: { chat_id: chatId }, body }, opts),
  ),
}
