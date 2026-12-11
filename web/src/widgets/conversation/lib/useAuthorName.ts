import { useEffect, useState } from 'react'
import { useUserName } from '@/entities/user'

/** Подпись автора, которого не удалось найти (удалён или больше не в группе). */
export const FORMER_MEMBER = 'Бывший участник'

/** Сколько ждать имя, прежде чем считать автора неизвестным, мс. */
const GIVE_UP_MS = 4000

/**
 * Имя автора для ленты. Пока профиль грузится — пустая строка; если он так и не нашёлся —
 * «Бывший участник». Кэш профилей и их пакетная догрузка — entities/user.
 */
export function useAuthorName(userId: number): string {
  const name = useUserName(userId)
  const [gaveUpFor, setGaveUpFor] = useState<number | null>(null)

  useEffect(() => {
    if (name !== undefined) return
    const timer = setTimeout(() => setGaveUpFor(userId), GIVE_UP_MS)
    return () => clearTimeout(timer)
  }, [name, userId])

  if (name !== undefined) return name
  return gaveUpFor === userId ? FORMER_MEMBER : ''
}
