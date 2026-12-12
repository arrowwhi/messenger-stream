import { useEffect, useMemo } from 'react'
import { useNavigate } from 'react-router'
import type { S } from '@/api'
import { chatColorKey, chatTitle } from '@/entities/chat'
import { useCallEntry } from '@/features/call-entry'
import { loadMembers, useChatMembers } from '@/features/chat-members'
import { CALLS_ENABLED } from '@/shared/config/features'
import { useMinuteClock } from '@/shared/hooks/useMinuteClock'
import { formatLastSeen } from '@/shared/lib/formatLastSeen'
import { realtime, useOnlineCount, usePresence } from '@/shared/realtime'
import { Avatar, IconButton } from '@/shared/ui'
import { groupSubtitle } from '../lib/membersLabel'
import { useTypingNames } from '../lib/useTypingNames'
import styles from './ConversationHeader.module.css'

export interface ConversationHeaderProps {
  chat: S['Chat']
  meId: number
}

/**
 * Шапка чата (DESIGN.md §2.2): аватар, название, подпись, звонок, «ещё»; на мобильном —
 * «назад». Подпись личного чата: «печатает…» › «в сети» › «был(а) в сети …» › пусто
 * (статус неизвестен); группы — «печатает…» или «5 участников, 2 в сети».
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
        ) : direct ? (
          <DirectSubtitle peerId={chat.peer?.id} />
        ) : (
          <GroupSubtitle chatId={chat.id} memberCount={chat.member_count} />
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

/** Статус собеседника: «в сети», «был(а) в сети …» или ничего, если статус неизвестен. */
function DirectSubtitle({ peerId }: { peerId: number | undefined }) {
  const presence = usePresence(peerId)
  if (presence?.online) return <p className={styles.subtitle}>в сети</p>
  if (presence?.lastSeenAt) return <LastSeen at={presence.lastSeenAt} />
  return null
}

/** «был(а) в сети …»: обновляется раз в минуту, пока подпись на экране. */
function LastSeen({ at }: { at: string }) {
  const now = useMinuteClock()
  return <p className={styles.subtitle}>{formatLastSeen(at, new Date(now))}</p>
}

/** «5 участников, 2 в сети»: участники — из стора сведений о группе (подгружаются). */
function GroupSubtitle({ chatId, memberCount }: { chatId: number; memberCount: number }) {
  const { members, status } = useChatMembers(chatId)
  useEffect(() => {
    if (status === 'idle') void loadMembers(chatId)
  }, [chatId, status])
  // Ошибка загрузки: повтор при повторном открытии чата и после восстановления связи
  // (`ready {recovered}`), а не в цикле — иначе при недоступном сервере запросы шли бы подряд.
  const failed = status === 'error'
  useEffect(() => {
    if (failed) void loadMembers(chatId)
    // Только при открытии чата: смена `failed` сама по себе не повод для повтора.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [chatId])
  useEffect(() => {
    if (!failed) return
    return realtime.onReady((_, info) => {
      if (info.recovered) void loadMembers(chatId)
    })
  }, [chatId, failed])
  const ids = useMemo(() => members?.map((m) => m.user.id) ?? [], [members])
  const online = useOnlineCount(ids)
  return <p className={styles.subtitle}>{groupSubtitle(memberCount, online)}</p>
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
