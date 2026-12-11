// Единственное место, где сессия связывается с побочными эффектами приложения.
//
// Подписка на переходы `status` хранилища сессии: вход в `authenticated` →
// onSessionOpened(user) (открыть WebSocket), уход из него → onSessionClosed() (закрыть
// WebSocket). Сюда же — тост «Сессия истекла», когда сессия потеряна (401 по REST или
// закрытие WebSocket кодом 4401), а не закрыта кнопкой «Выйти».
//
// Подключается один раз из App (startSessionEffects в useEffect); отписка закрывает
// открытую сессию эффектов, поэтому двойной эффект StrictMode и HMR не оставляют
// лишних подписок и соединений.

import type { S } from '@/api'
import { useSessionStore, type SessionStatus } from '@/entities/session'
import { AUTH_TEXT, isLogoutInProgress } from '@/features/auth'
import { toast } from '@/shared/ui'
import { ws } from '@/ws'

/** Сессия открыта (вход, регистрация или удачная проверка при старте): открыть WebSocket. */
function onSessionOpened(user: S['Me']): void {
  void user
  ws.connectUser()
}

/**
 * Сессия закрыта (выход, 401 или отписка при размонтировании): закрыть WebSocket без
 * повторов. Потерю авторизации со стороны WebSocket (закрытие 4401) ловит подписка
 * `ws.onAuthLost` в startSessionEffects и сбрасывает сессию — дальше обычный путь сюда.
 */
function onSessionClosed(): void {
  ws.disconnect()
}

/** Почему сессия закончилась в последний раз; null — не заканчивалась после входа. */
export type SessionEndReason = 'logout' | 'expired'

let lastEndReason: SessionEndReason | null = null

/**
 * Причина последнего ухода из `authenticated`. Страж маршрутов не подставляет `next`
 * после обычного выхода.
 */
export function sessionEndReason(): SessionEndReason | null {
  return lastEndReason
}

function transition(from: SessionStatus, to: SessionStatus): void {
  if (from === to) return
  if (to === 'authenticated') {
    lastEndReason = null
    const { user } = useSessionStore.getState()
    if (user) onSessionOpened(user)
    return
  }
  if (from !== 'authenticated') return
  // Флаг выхода читается синхронно внутри set() хранилища — до того, как выход завершится.
  lastEndReason = isLogoutInProgress() ? 'logout' : 'expired'
  onSessionClosed()
  if (lastEndReason === 'expired') toast.show({ text: AUTH_TEXT.sessionExpired })
}

/** Подписаться на переходы сессии. Возвращает отписку. */
export function startSessionEffects(): () => void {
  let status = useSessionStore.getState().status
  // Подписка позже входа (HMR, повторный эффект StrictMode): открыть то, что уже открыто.
  if (status === 'authenticated') transition('unknown', status)
  const unsubscribe = useSessionStore.subscribe((state) => {
    const prev = status
    status = state.status
    transition(prev, status)
  })
  // Сервер закрыл WebSocket кодом 4401: сессии больше нет — как 401 по REST.
  const offAuth = ws.onAuthLost(() => useSessionStore.getState().reset())
  return () => {
    offAuth()
    unsubscribe()
    if (status === 'authenticated') onSessionClosed()
  }
}
