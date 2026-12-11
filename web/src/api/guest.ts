// Вход гостя по ссылке `/g/<token>` (без аккаунта).

import type { Body, PathParams } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

type Token = PathParams<'getGuestLinkPreview'>['token']

export const guest = {
  /** Сведения о звонке; ссылка отозвана или звонок закончился — 404 `guest_link_invalid`. */
  preview: endpoint(
    'getGuestLinkPreview',
    (send) => (token: Token, opts?: RequestOptions) => send({ path: { token } }, opts),
  ),
  /** Гостевая сессия: `guest_token` для `/ws/guest` и `api.calls.iceServers({ guestToken })`. */
  createSession: endpoint(
    'createGuestSession',
    (send) => (token: Token, body: Body<'createGuestSession'>, opts?: RequestOptions) =>
      send({ path: { token }, body }, opts),
  ),
}
