// Участники группы и управление ею.

import type { Body, PathParams } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

type ChatId = PathParams<'listMembers'>['chat_id']

export const members = {
  /** Владелец первым, остальные по имени; без пагинации. */
  list: endpoint(
    'listMembers',
    (send) => (chatId: ChatId, opts?: RequestOptions) => send({ path: { chat_id: chatId } }, opts),
  ),
  /** Добавить (только владелец); ответ — полный список после добавления. */
  add: endpoint(
    'addMembers',
    (send) => (chatId: ChatId, body: Body<'addMembers'>, opts?: RequestOptions) =>
      send({ path: { chat_id: chatId }, body }, opts),
  ),
  /**
   * Свой id — выйти: владелец при других участниках — 409 `owner_must_transfer`,
   * владелец-единственный участник удаляет группу вместе с перепиской (204, `chat.removed`).
   * Чужой id — удалить (только владелец).
   */
  remove: endpoint(
    'removeMember',
    (send) =>
      (chatId: ChatId, userId: PathParams<'removeMember'>['user_id'], opts?: RequestOptions) =>
        send({ path: { chat_id: chatId, user_id: userId } }, opts),
  ),
  /** Передать группу участнику; прежний владелец остаётся участником. */
  transferOwnership: endpoint(
    'transferOwnership',
    (send) => (chatId: ChatId, body: Body<'transferOwnership'>, opts?: RequestOptions) =>
      send({ path: { chat_id: chatId }, body }, opts),
  ),
}
