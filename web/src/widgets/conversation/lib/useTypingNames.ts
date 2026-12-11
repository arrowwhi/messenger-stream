import { useEffect, useMemo } from 'react'
import { ensureUsers, useUsersStore } from '@/entities/user'
import { useTypingUsers } from '@/shared/realtime'

export interface TypingNames {
  /** Кто печатает (без меня), в порядке начала. */
  ids: number[]
  /** Имена тех же людей; `undefined` — профиль ещё грузится. */
  names: (string | undefined)[]
}

/** Кто печатает в чате и их имена; профили догружаются сами. */
export function useTypingNames(chatId: number, meId: number): TypingNames {
  const all = useTypingUsers(chatId)
  // Слой realtime уже не показывает мои кадры; фильтр — на случай кадра раньше `ready`.
  const ids = useMemo(
    () => (all.includes(meId) ? all.filter((id) => id !== meId) : all),
    [all, meId],
  )
  // Строка как ключ выбора: перерисовка только при смене имён, а не всего кэша профилей.
  const joined = useUsersStore((s) => ids.map((id) => s.byId[id]?.name ?? '\u0000').join('\u0001'))

  useEffect(() => {
    if (ids.length) ensureUsers(ids)
  }, [ids])

  const names = ids.length
    ? joined.split('\u0001').map((name) => (name === '\u0000' ? undefined : name))
    : []
  return { ids, names }
}
