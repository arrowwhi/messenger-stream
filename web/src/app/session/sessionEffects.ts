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
import { startRingBuffer } from '@/features/call-entry'
import { resetReactions } from '@/features/react-to-message'
import { resetSendState } from '@/features/send-message'
import { resetMembers } from '@/features/chat-members'
import { connectRealtimeSource, resetPresence, resetTyping } from '@/shared/realtime'
import { toast } from '@/shared/ui'
import { ws, wsRealtimeSource } from '@/ws'

let stopChatsSync: (() => void) | null = null
let stopRingBuffer: (() => void) | null = null

/**
 * Сессия открыта (вход, регистрация или удачная проверка при старте): кэш имён,
 * подписка стора чатов на живые события, затем соединение WebSocket — подписка раньше
 * соединения, чтобы первый `ready` не прошёл мимо.
 */
function onSessionOpened(user: S['Me']): void {
  putUsers([user])
  stopChatsSync = startChatsSync()
  // Входящие вызовы до загрузки слоя звонка (он грузится после входа отдельным чанком).
  if (import.meta.env.VITE_CALLS_ENABLED === '1') stopRingBuffer = startRingBuffer()
  ws.connectUser()
}

/** Сессия закрыта (выход, 401 или отписка при размонтировании): соединение и данные сессии. */
function onSessionClosed(): void {
  ws.disconnect()
  stopChatsSync?.()
  stopChatsSync = null
  stopRingBuffer?.()
  stopRingBuffer = null
  resetChats()
  resetUsers()
  resetTyping()
  resetPresence()
  resetSendState()
  resetReactions()
  resetMembers()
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
  // Кадры клиента WebSocket — в фасад живых событий shared/realtime (единственная точка
  // подключения источника); экраны и сторы слушают фасад, а не @/ws.
  const offRealtime = connectRealtimeSource(wsRealtimeSource)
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
  // Сервер закрыл WebSocket кодом 4401: сессии больше нет — как 401 по REST (тост «Сессия истекла»).
  const offAuth = ws.onAuthLost(() => useSessionStore.getState().reset())
  return () => {
    offAuth()
    unsubscribe()
    if (status === 'authenticated') onSessionClosed()
    offRealtime()
  }
}
