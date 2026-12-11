// Регистрация по инвайту, вход, выход. Сессия — cookie `stream_session`, её ставит сервер.

import type { Body } from './contract'
import { endpoint } from './endpoint'
import type { RequestOptions } from './http'

export const auth = {
  /** Регистрация по инвайту; сразу открывает сессию. */
  register: endpoint(
    'register',
    (send) => (body: Body<'register'>, opts?: RequestOptions) => send({ body }, opts),
  ),
  /** Вход. Неверный логин или пароль — 401 `invalid_credentials` (сессия при этом не сбрасывается). */
  login: endpoint(
    'login',
    (send) => (body: Body<'login'>, opts?: RequestOptions) => send({ body }, opts),
  ),
  logout: endpoint('logout', (send) => (opts?: RequestOptions) => send({}, opts)),
}
