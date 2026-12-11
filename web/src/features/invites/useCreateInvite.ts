import { useCallback, useState } from 'react'
import { api, isApiError, type S } from '@/api'
import { toast } from '@/shared/ui'

/** Текст ошибки создания инвайта. У `invite_limit` — текст сервера (про лимит 20). */
export function createInviteErrorText(e: unknown): string {
  if (isApiError(e, 'invite_limit')) {
    return e.message || 'Активных приглашений не может быть больше 20.'
  }
  if (isApiError(e, 'network')) return 'Нет соединения с сервером. Попробуйте ещё раз'
  if (isApiError(e, 'rate_limited')) return 'Слишком много запросов. Попробуйте чуть позже'
  if (isApiError(e, 'forbidden')) return e.message || 'Создавать приглашения нельзя'
  return 'Не удалось создать приглашение'
}

export interface CreateInvite {
  /** Создать инвайт: при успехе открывается окно C2, при ошибке — тост. */
  create(): Promise<S['Invite'] | null>
  pending: boolean
  /** Созданный инвайт, пока открыто окно C2; иначе null. */
  invite: S['Invite'] | null
  close(): void
}

/**
 * Создание приглашения по кнопке. Запрос уходит по нажатию (а не при открытии окна),
 * чтобы повторный рендер или двойной вызов эффекта не создавали лишних инвайтов.
 */
export function useCreateInvite(onCreated?: (invite: S['Invite']) => void): CreateInvite {
  const [pending, setPending] = useState(false)
  const [invite, setInvite] = useState<S['Invite'] | null>(null)

  const create = useCallback(async () => {
    if (pending) return null
    setPending(true)
    try {
      const created = await api.invites.create()
      setInvite(created)
      onCreated?.(created)
      return created
    } catch (e) {
      toast.show({ tone: 'error', text: createInviteErrorText(e) })
      return null
    } finally {
      setPending(false)
    }
  }, [pending, onCreated])

  const close = useCallback(() => setInvite(null), [])
  return { create, pending, invite, close }
}
