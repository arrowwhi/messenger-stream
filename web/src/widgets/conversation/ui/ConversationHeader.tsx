import { useNavigate } from 'react-router'
import type { S } from '@/api'
import { chatColorKey, chatTitle } from '@/entities/chat'
import { CALLS_ENABLED } from '@/shared/config/features'
import { Avatar, IconButton } from '@/shared/ui'
import { membersLabel } from '../lib/membersLabel'
import { useTypingNames } from '../lib/useTypingNames'
import styles from './ConversationHeader.module.css'

export interface ConversationHeaderProps {
  chat: S['Chat']
  meId: number
}

/**
 * Шапка чата (DESIGN.md §2.2): аватар, название, подпись («N участников» или «печатает…»),
 * звонок, «ещё»; на мобильном — «назад».
 */
export function ConversationHeader({ chat, meId }: ConversationHeaderProps) {
  const navigate = useNavigate()
  const title = chatTitle(chat)
  const direct = chat.type === 'direct'
  // Озвучивает строка над полем ввода; здесь — только визуально.
  const typing = useTypingNames(chat.id, meId).ids.length > 0

  return (
    <header className={styles.header}>
      <IconButton
        icon="arrowLeft"
        label="Назад к чатам"
        className={styles.back}
        onClick={() => navigate('/chats')}
      />
      <Avatar name={title} colorKey={chatColorKey(chat)} size={40} className={styles.avatar} />
      <div className={styles.titles}>
        <h1 className={styles.title}>{title}</h1>
        {typing ? (
          <p className={styles.subtitle} data-typing="">
            печатает…
          </p>
        ) : (
          !direct && <p className={styles.subtitle}>{membersLabel(chat.member_count)}</p>
        )}
      </div>
      {CALLS_ENABLED && (
        <IconButton
          icon="phone"
          label={direct ? 'Позвонить' : 'Начать звонок'}
          // TODO(звонки): точка входа в звонок — подключит экран звонка (этап 4–5).
          onClick={() => {}}
        />
      )}
      <IconButton
        icon="more"
        label="Информация о чате"
        onClick={() => navigate(`/chats/${chat.id}/info`)}
      />
    </header>
  )
}
