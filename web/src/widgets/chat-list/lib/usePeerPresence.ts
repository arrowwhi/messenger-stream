import { useMinuteClock } from '@/shared/hooks/useMinuteClock'
import { formatLastSeen, formatLastSeenShort } from '@/shared/lib/formatLastSeen'
import { usePresence } from '@/shared/realtime'

export interface PeerPresence {
  /** Точка «в сети» на аватаре. */
  online: boolean
  /** Плашка на аватаре («5 мин», «3 ч», «2 д»); пусто — не показывать. */
  badge: string
  /** Статус для подписи экранного диктора: «в сети», «был(а) в сети …» или пусто. */
  label: string
}

/**
 * Статус собеседника личного чата для строки списка (null — группа или нет собеседника).
 * Минутные часы подписываются, только когда есть что пересчитывать (не в сети и известно,
 * когда был), — остальные строки по таймеру не перерисовываются.
 */
export function usePeerPresence(peerId: number | null | undefined): PeerPresence {
  const presence = usePresence(peerId)
  const online = presence?.online ?? false
  const lastSeenAt = online ? null : (presence?.lastSeenAt ?? null)
  const now = useMinuteClock(lastSeenAt !== null)
  if (lastSeenAt === null) return { online, badge: '', label: online ? 'в сети' : '' }
  const date = new Date(now)
  return {
    online,
    badge: formatLastSeenShort(lastSeenAt, date),
    label: formatLastSeen(lastSeenAt, date),
  }
}
