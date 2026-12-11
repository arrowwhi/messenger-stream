import { Navigate, Outlet, useLocation } from 'react-router'
import { useSessionStore } from '@/entities/session'
import { sessionEndReason } from '../session/sessionEffects'

/**
 * Только для вошедших: гостя ведёт на /login?next=<путь+query+hash>. После обычного
 * выхода — просто на /login. Статус уже известен: проверку ждёт SessionGate выше.
 */
export function RequireAuth() {
  const status = useSessionStore((s) => s.status)
  const location = useLocation()
  if (status === 'authenticated') return <Outlet />

  const next = `${location.pathname}${location.search}${location.hash}`
  if (sessionEndReason() === 'logout' || next === '/') return <Navigate to="/login" replace />
  return <Navigate to={`/login?${new URLSearchParams({ next })}`} replace />
}
