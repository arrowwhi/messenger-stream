// Сессия: кто я и действия входа/выхода. Только данные и действия — без роутера и
// WebSocket: на экран входа переводит страж маршрутов, глядя на `status`.
//
// Ответ 401 `unauthorized` (кроме запросов гостя) сбрасывает сессию в `anonymous`, если
// запрос начат после последнего успешного входа или регистрации: запоздавший 401 на
// запрос, ушедший ещё без cookie, только что открытую сессию не трогает.

import { create } from 'zustand'
import { api, isApiError, lastRequestSeq, onUnauthorized } from '../../api'
import type { Body, S } from '../../api'

/** `unknown` — ещё не проверяли (до bootstrap) или проверка не удалась не из-за сессии. */
export type SessionStatus = 'unknown' | 'authenticated' | 'anonymous'

export interface SessionState {
  status: SessionStatus
  user: S['Me'] | null
  /**
   * Проверка сессии при старте (GET /api/me): успех → authenticated, 401 → anonymous;
   * иная ошибка пробрасывается, status остаётся прежним. Результат не перетирает
   * вход или выход, завершившиеся, пока шла проверка.
   */
  bootstrap(signal?: AbortSignal): Promise<void>
  login(body: Body<'login'>): Promise<void>
  /** Регистрация по инвайту; сервер сразу открывает сессию. */
  register(body: Body<'register'>): Promise<void>
  /** Выход: состояние сбрасывается после успеха или 401; сетевая ошибка пробрасывается. */
  logout(): Promise<void>
  /** PATCH /api/me; обновляет `user`. */
  updateProfile(body: Body<'updateMe'>): Promise<void>
  /** Забыть пользователя: `anonymous`. */
  reset(): void
}

// Номер «поколения» сессии: растёт при каждом входе, выходе и сбросе. Bootstrap применяет
// результат, только если поколение не сменилось, пока шёл запрос.
let epoch = 0
// Из нескольких одновременных bootstrap применяется только последний.
let bootstrapSeq = 0
// Номер последнего запроса, начатого до последнего успешного входа или регистрации:
// 401 на такие запросы (ушли ещё без cookie) сессию не сбрасывает.
let authenticatedAfterSeq = 0

export const useSessionStore = create<SessionState>()((set) => {
  const authenticate = (user: S['Me']) => {
    epoch++
    authenticatedAfterSeq = lastRequestSeq()
    set({ status: 'authenticated', user })
  }
  const reset = () => {
    epoch++
    set({ status: 'anonymous', user: null })
  }

  return {
    status: 'unknown',
    user: null,

    async bootstrap(signal) {
      const seq = ++bootstrapSeq
      const startedAt = epoch
      const current = () => seq === bootstrapSeq && startedAt === epoch
      try {
        const user = await api.me.get({ signal })
        if (current()) set({ status: 'authenticated', user })
      } catch (e) {
        if (isApiError(e, 'unauthorized')) {
          if (current()) set({ status: 'anonymous', user: null })
          return
        }
        throw e
      }
    },

    async login(body) {
      authenticate(await api.auth.login(body))
    },

    async register(body) {
      authenticate(await api.auth.register(body))
    },

    async logout() {
      try {
        await api.auth.logout()
      } catch (e) {
        if (!isApiError(e, 'unauthorized')) throw e
      }
      reset()
    },

    async updateProfile(body) {
      const startedAt = epoch
      const user = await api.me.update(body)
      if (startedAt === epoch) set({ user })
    },

    reset,
  }
})

// Потеря сессии — сброс. Подписка одна на модуль. Запоздавший 401 на запрос, начатый до
// последнего входа, не сбрасывает только что открытую сессию.
onUnauthorized(({ requestSeq }) => {
  if (requestSeq <= authenticatedAfterSeq) return
  useSessionStore.getState().reset()
})
