// Единственное место, где сессия связывается с побочными эффектами приложения.
//
// Подписка на переходы `status` хранилища сессии: вход в `authenticated` →
// onSessionOpened(user), уход из него → onSessionClosed(). Сюда же — тост «Сессия
// истекла», когда сессия потеряна (401), а не закрыта кнопкой «Выйти».
//
// Подключается один раз из App (startSessionEffects в useEffect); отписка закрывает
// открытую сессию эффектов, поэтому двойной эффект StrictMode и HMR не оставляют
// лишних подписок и соединений.

import type { S } from '@/api'
import { resetChats, startChatsSync } from '@/entities/chat'
import { useSessionStore, type SessionStatus } from '@/entities/session'
import { putUsers, resetUsers } from '@/entities/user'
import { AUTH_TEXT, isLogoutInProgress } from '@/features/auth'
import { resetSendState } from '@/features/send-message'
import { toast } from '@/shared/ui'

let stopChatsSync: (() => void) | null = null

/**
 * Сессия открыта (вход, регистрация или удачная проверка при старте).
 *
 * Точка подключения WebSocket (Ф2): здесь клиент впишет `ws.connectUser()` и
 * `connectRealtimeSource(wsRealtimeSource)` (shared/realtime — единственный фасад событий).
 */
function onSessionOpened(user: S['Me']): void {
  putUsers([user])
  stopChatsSync = startChatsSync()
}

/**
 * Сессия закрыта (выход, 401 или отписка при размонтировании).
 *
 * Точка подключения WebSocket (Ф2): здесь клиент впишет `ws.disconnect()`. Потерю
 * авторизации на стороне WebSocket клиент сообщит подпиской в startSessionEffects:
 * `ws.onAuthLost(() => useSessionStore.getState().reset())` (с отпиской в cleanup).
 */
function onSessionClosed(): void {
  stopChatsSync?.()
  stopChatsSync = null
  resetChats()
  resetUsers()
  resetSendState()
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
    // Смена имени в профиле сразу видна в кэше имён (превью «Вы», шапка списка).
    if (state.status === 'authenticated' && state.user) putUsers([state.user])
  })
  return () => {
    unsubscribe()
    if (status === 'authenticated') onSessionClosed()
  }
}
