import { useNavigate } from 'react-router'
import type { S } from '@/api'
import { chatColorKey, chatTitle } from '@/entities/chat'
import { useCallEntry } from '@/features/call-entry'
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
      {CALLS_ENABLED && <CallButton chat={chat} />}
      <IconButton
        icon="more"
        label="Информация о чате"
        onClick={() => navigate(`/chats/${chat.id}/info`)}
      />
    </header>
  )
}

/**
 * Кнопка звонка: группа — вход в комнату, личный чат — вызов. Идёт звонок в этом чате —
 * развернуть его; в другом — неактивна с подсказкой. Пока слой звонка не загружен —
 * неактивна. Вход зовётся синхронно из нажатия (запрос микрофона требует жеста).
 */
function CallButton({ chat }: { chat: S['Chat'] }) {
  const ready = useCallEntry((s) => s.ready)
  const loadFailed = useCallEntry((s) => s.loadFailed)
  const retryLoad = useCallEntry((s) => s.retryLoad)
  const busy = useCallEntry((s) => s.busy)
  const callChatId = useCallEntry((s) => s.chatId)
  const start = useCallEntry((s) => s.start)
  const expand = useCallEntry((s) => s.expand)
  const direct = chat.type === 'direct'

  if (!ready && loadFailed) {
    return (
      <IconButton
        icon="phone"
        label="Звонки не загрузились. Нажмите, чтобы повторить"
        onClick={() => retryLoad?.()}
      />
    )
  }
  if (busy && callChatId === chat.id) {
    return <IconButton icon="phone" label="Развернуть звонок" onClick={() => expand?.()} />
  }
  const label = busy
    ? 'Вы уже в звонке'
    : direct
      ? 'Позвонить'
      : chat.call
        ? 'Войти в звонок'
        : 'Начать звонок'
  return (
    <IconButton
      icon="phone"
      label={label}
      disabled={!ready || !start || busy}
      onClick={() => start?.(chat.id, chat.type)}
    />
  )
}
