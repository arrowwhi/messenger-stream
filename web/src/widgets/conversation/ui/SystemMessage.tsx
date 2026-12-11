import { memo, useEffect } from 'react'
import type { S } from '@/api'
import { systemEventText, systemEventUserIds } from '@/entities/chat'
import { ensureUsers, useUsersStore } from '@/entities/user'
import { READ_ID_ATTR } from '@/features/read-tracking'
import styles from './SystemMessage.module.css'

export interface SystemMessageProps {
  message: S['Message']
  meId: number
  chatType: S['Chat']['type']
}

/** Системное сообщение по центру ленты; тексты — общие со списком чатов (entities/chat). */
function SystemMessageImpl({ message, meId, chatType }: SystemMessageProps) {
  const byId = useUsersStore((s) => s.byId)

  useEffect(() => {
    ensureUsers([message.author_id, ...systemEventUserIds(message)])
  }, [message])

  const text = systemEventText(message, {
    meId,
    chatType,
    nameOf: (id) => byId[id]?.name,
  })
  const readAttr = message.author_id !== meId ? { [READ_ID_ATTR]: String(message.id) } : undefined
  return (
    <div className={styles.row} {...readAttr}>
      <p className={styles.text}>{text}</p>
    </div>
  )
}

export const SystemMessage = memo(SystemMessageImpl)
