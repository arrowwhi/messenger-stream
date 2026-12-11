// Одноразовые приглашения. Ссылку `<origin>/register/<code>` собирает клиент.

import type { PathParams, Query } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

export const invites = {
  /** Мои инвайты (активные и использованные), новые первыми; курсорная пагинация. */
  list: endpoint(
    'listInvites',
    (send) => (query?: Query<'listInvites'>, opts?: RequestOptions) => send({ query }, opts),
  ),
  /** Новый инвайт; больше 20 активных — 409 `invite_limit`. */
  create: endpoint('createInvite', (send) => (opts?: RequestOptions) => send({}, opts)),
  /** Кто пригласил — для экрана регистрации; недействительный — 404 `invite_invalid`. */
  preview: endpoint(
    'getInvitePreview',
    (send) => (code: PathParams<'getInvitePreview'>['code'], opts?: RequestOptions) =>
      send({ path: { code } }, opts),
  ),
  /** Отозвать свой активный инвайт; использованный — 409 `invite_used`. */
  revoke: endpoint(
    'revokeInvite',
    (send) => (inviteId: PathParams<'revokeInvite'>['invite_id'], opts?: RequestOptions) =>
      send({ path: { invite_id: inviteId } }, opts),
  ),
}
