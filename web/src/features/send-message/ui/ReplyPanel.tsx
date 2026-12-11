import type { S } from '@/api'
import { useUserName } from '@/entities/user'
import { IconButton } from '@/shared/ui'
import styles from './ReplyPanel.module.css'

export interface ReplyPanelProps {
  reply: S['ReplyPreview']
  onCancel: () => void
}

/** Панель ответа над полем (DESIGN.md §2.2): полоса, «Ответ: Имя», строка текста, крестик. */
export function ReplyPanel({ reply, onCancel }: ReplyPanelProps) {
  const name = useUserName(reply.author_id) ?? ''
  return (
    <div className={styles.panel}>
      <div className={styles.body}>
        <span className={styles.name}>Ответ: {name}</span>
        <span className={styles.text}>{reply.text}</span>
      </div>
      <IconButton icon="close" label="Отменить ответ" size={32} onClick={onCancel} />
    </div>
  )
}
