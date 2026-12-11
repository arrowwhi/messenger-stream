import { Navigate, Outlet, useSearchParams } from 'react-router'
import { useSessionStore } from '@/entities/session'
import { DEFAULT_AFTER_LOGIN, safeNext } from './safeNext'

/**
 * Только для гостей (вход, регистрация): вошедшего ведёт на `next`, если он безопасен,
 * иначе в /chats. Так же срабатывает и сразу после успешного входа или регистрации.
 */
export function RequireAnonymous() {
  const status = useSessionStore((s) => s.status)
  const [params] = useSearchParams()
  if (status !== 'authenticated') return <Outlet />
  return <Navigate to={safeNext(params.get('next')) ?? DEFAULT_AFTER_LOGIN} replace />
}
