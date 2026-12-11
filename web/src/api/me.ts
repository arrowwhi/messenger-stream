// Профиль текущего пользователя.

import type { Body } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

export const me = {
  /** Мой профиль; заодно проверка сессии при загрузке приложения. */
  get: endpoint('getMe', (send) => (opts?: RequestOptions) => send({}, opts)),
  /** Меняет только переданные поля; пустая строка в `email` удаляет email. */
  update: endpoint(
    'updateMe',
    (send) => (body: Body<'updateMe'>, opts?: RequestOptions) => send({ body }, opts),
  ),
}
