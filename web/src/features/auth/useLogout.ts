import { useCallback, useRef, useState } from 'react'
import { isApiError } from '@/api'
import { useSessionStore } from '@/entities/session'
import { toast } from '@/shared/ui'
import { AUTH_TEXT } from './messages'

// Идёт ли выход по кнопке. Подписчики сессии (app/session/sessionEffects) читают флаг в
// момент перехода в `anonymous`, чтобы отличить обычный выход от потери сессии (401):
// после выхода нет тоста «Сессия истекла» и не подставляется `next`.
let logoutInProgress = false

/** Сессия закрывается по кнопке «Выйти», а не теряется. */
export function isLogoutInProgress(): boolean {
  return logoutInProgress
}

/**
 * Выход из аккаунта. Переход на /login делает страж маршрутов; при ошибке — тост,
 * сессия остаётся открытой.
 */
export function useLogout(): { logout: () => Promise<void>; pending: boolean } {
  const [pending, setPending] = useState(false)
  const pendingRef = useRef(false)

  const logout = useCallback(async () => {
    if (pendingRef.current) return
    pendingRef.current = true
    setPending(true)
    logoutInProgress = true
    try {
      await useSessionStore.getState().logout()
    } catch (e) {
      toast.show({
        tone: 'error',
        text: isApiError(e, 'network') ? AUTH_TEXT.logoutNetwork : AUTH_TEXT.logoutFailed,
      })
    } finally {
      logoutInProgress = false
      pendingRef.current = false
      setPending(false)
    }
  }, [])

  return { logout, pending }
}
