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
import { usePeerPresence } from './lib/usePeerPresence'
import styles from './ChatListItem.module.css'

/** Разделитель имён в ключе подписки: в именах его не бывает. */
const NAME_SEPARATOR = '\u0000'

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
  // Точка «в сети» или плашка «5 мин» — только у личного чата (собеседник); у группы нет.
  const peer = usePeerPresence(chat?.type === 'direct' ? chat.peer?.id : null)

  // Подписка только на имена, нужные этой строке (автор, участники события, кто печатает):
  // загрузка чужих имён в кэш строку не перерисовывает. Селектор возвращает строку —
  // её сравнение по значению не требует shallow.
  const neededIds = chat ? [...new Set(previewUserIds(chat, typingUserIds))].join(',') : ''
  const namesKey = useUsersStore((s) =>
    neededIds
      ? neededIds
          .split(',')
          .map((id) => s.byId[Number(id)]?.name ?? '')
          .join(NAME_SEPARATOR)
      : '',
  )
  useEffect(() => {
    if (neededIds) ensureUsers(neededIds.split(',').map(Number))
  }, [neededIds])

  if (!chat) return null

  const names = new Map<number, string>()
  const loaded = namesKey.split(NAME_SEPARATOR)
  neededIds.split(',').forEach((id, i) => {
    if (loaded[i]) names.set(Number(id), loaded[i])
  })
  const nameOf = (id: number) => names.get(id)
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
        aria-label={chatAriaLabel(chat, preview, status, time, peer.label)}
      >
        <Avatar
          name={title}
          colorKey={chatColorKey(chat)}
          size={avatarSize}
          online={peer.online}
          lastSeenLabel={peer.badge}
        />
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
