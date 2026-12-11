import { memo, useEffect } from 'react'
import { Link } from 'react-router'
import { chatColorKey, chatTitle, useChat } from '@/entities/chat'
import { useSessionStore } from '@/entities/session'
import { ensureUsers, useUsersStore } from '@/entities/user'
import { useTypingUsers } from '@/shared/realtime'
import { Avatar, CountBadge, Icon, type AvatarSize } from '@/shared/ui'
import {
  chatAriaLabel,
  chatPreview,
  chatTime,
  ownMessageStatus,
  previewUserIds,
} from './lib/preview'
import styles from './ChatListItem.module.css'

export interface ChatListItemProps {
  chatId: number
  selected: boolean
  avatarSize: AvatarSize
  /** Полночь текущего дня (мс): строка перерисовывается, когда наступает новый день. */
  today: number
}

/** Элемент списка чатов (DESIGN.md §2.2): аватар, название, время, статус, превью, счётчик. */
export const ChatListItem = memo(function ChatListItem({
  chatId,
  selected,
  avatarSize,
  today,
}: ChatListItemProps) {
  const chat = useChat(chatId)
  const meId = useSessionStore((s) => s.user?.id ?? null)
  const typingUserIds = useTypingUsers(chatId)
  const users = useUsersStore((s) => s.byId)

  const neededIds = chat ? previewUserIds(chat, typingUserIds).join(',') : ''
  useEffect(() => {
    if (neededIds) ensureUsers(neededIds.split(',').map(Number))
  }, [neededIds])

  if (!chat) return null

  const nameOf = (id: number) => users[id]?.name
  const title = chatTitle(chat)
  const preview = chatPreview(chat, { meId, typingUserIds, nameOf })
  const status = ownMessageStatus(chat, meId)
  const time = chatTime(chat, new Date(today))

  return (
    <li className={styles.item}>
      <Link
        to={`/chats/${chat.id}`}
        className={styles.row}
        data-chat-row=""
        aria-current={selected ? 'page' : undefined}
        aria-label={chatAriaLabel(chat, preview, status, time)}
      >
        <Avatar name={title} colorKey={chatColorKey(chat)} size={avatarSize} />
        <span className={styles.text}>
          <span className={styles.top}>
            <span className={styles.name}>{title}</span>
            {status && (
              <span className={styles.status} data-status={status}>
                <Icon name={status === 'read' ? 'checkDouble' : 'check'} size={16} />
              </span>
            )}
            <span className={styles.time}>{time}</span>
          </span>
          <span className={styles.bottom}>
            <span className={styles.preview} data-kind={preview.kind}>
              {preview.kind === 'call' && <Icon name="phone" size={16} />}
              {preview.kind === 'missed' && <Icon name="phoneOff" size={16} />}
              <span className={styles.previewText}>
                {preview.author && `${preview.author}: `}
                {preview.text}
              </span>
            </span>
            <CountBadge count={chat.unread_count} />
          </span>
        </span>
      </Link>
    </li>
  )
})
