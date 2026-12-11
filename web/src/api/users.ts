// Общий список пользователей.

import type { Query } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

export const users = {
  /**
   * Без `ids` — все, кроме меня, по имени; `q` — подстрока имени или логина; курсор.
   * С `ids` — профили этих пользователей (включая меня) в порядке `ids`, без пагинации;
   * `q` и `cursor` вместе с `ids` — 400.
   */
  search: endpoint(
    'searchUsers',
    (send) => (query?: Query<'searchUsers'>, opts?: RequestOptions) => send({ query }, opts),
  ),
}
