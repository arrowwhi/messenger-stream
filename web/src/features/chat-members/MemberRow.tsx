import { UserStaticRow, type UserStaticRowProps } from '@/features/user-picker'
import { useMinuteClock } from '@/shared/hooks/useMinuteClock'
import { formatLastSeen } from '@/shared/lib/formatLastSeen'
import { usePresence } from '@/shared/realtime'

/**
 * Участник группы: точка «в сети» и статус после логина («@anna · в сети», «@anna · был(а)
 * в сети …»). У себя статуса нет. Минутные часы — только пока показано «был(а) в сети».
 */
export function MemberRow({ meId, ...props }: UserStaticRowProps & { meId: number }) {
  const presence = usePresence(props.user.id === meId ? null : props.user.id)
  const online = presence?.online ?? false
  const lastSeenAt = online ? null : (presence?.lastSeenAt ?? null)
  const now = useMinuteClock(lastSeenAt !== null)
  const status = online
    ? 'в сети'
    : lastSeenAt !== null
      ? formatLastSeen(lastSeenAt, new Date(now))
      : undefined
  return <UserStaticRow {...props} online={online} status={status || undefined} />
}
