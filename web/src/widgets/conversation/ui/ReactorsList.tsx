import type { Reaction } from '@/entities/message'
import { userColorKey } from '@/entities/user'
import { Avatar } from '@/shared/ui'
import { useAuthorName } from '../lib/useAuthorName'
import styles from './ReactorsList.module.css'

function Reactor({ userId, me }: { userId: number; me: boolean }) {
  const name = useAuthorName(userId)
  return (
    <li className={styles.item}>
      <Avatar name={name} colorKey={userColorKey(userId)} size={32} />
      <span className={styles.name}>{me ? `${name} (вы)` : name}</span>
    </li>
  )
}

/** Кто поставил реакцию (DESIGN.md B9): эмодзи, счётчик и имена в порядке постановки. */
export function ReactorsList({ reaction, meId }: { reaction: Reaction; meId: number }) {
  return (
    <div className={styles.root}>
      <p className={styles.head}>
        <span aria-hidden="true">{reaction.emoji}</span>
        <span>{reaction.count}</span>
      </p>
      <ul className={styles.list} aria-label={`Поставили ${reaction.emoji}`}>
        {reaction.user_ids.map((id) => (
          <Reactor key={id} userId={id} me={id === meId} />
        ))}
      </ul>
    </div>
  )
}
