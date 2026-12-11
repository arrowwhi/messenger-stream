// Настройки ICE и гостевая ссылка звонка.

import type { PathParams } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

type ChatId = PathParams<'getGuestLink'>['chat_id']

export const calls = {
  /** STUN/TURN; гостю — с `{ guestToken }`. Запросить заново до истечения `ttl`. */
  iceServers: endpoint('getIceServers', (send) => (opts?: RequestOptions) => send({}, opts)),
  guestLink: {
    /** Ссылка текущего звонка; не в звонке — 403 `not_in_call`, ссылки нет — 404. */
    get: endpoint(
      'getGuestLink',
      (send) => (chatId: ChatId, opts?: RequestOptions) =>
        send({ path: { chat_id: chatId } }, opts),
    ),
    /** Создать (или получить существующую) ссылку группового звонка. */
    create: endpoint(
      'createGuestLink',
      (send) => (chatId: ChatId, opts?: RequestOptions) =>
        send({ path: { chat_id: chatId } }, opts),
    ),
    /** Отозвать; ссылки нет — тоже успех. */
    revoke: endpoint(
      'revokeGuestLink',
      (send) => (chatId: ChatId, opts?: RequestOptions) =>
        send({ path: { chat_id: chatId } }, opts),
    ),
  },
}
