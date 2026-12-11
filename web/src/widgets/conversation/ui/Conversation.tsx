import { useEffect, useRef } from 'react'
import type { S } from '@/api'
import { chatTitle, getChat } from '@/entities/chat'
import { useConversationStore } from '@/entities/message'
import { Composer } from '@/features/send-message'
import { useRealtimeStatus } from '@/shared/realtime'
import { useBrowserOffline } from '../lib/useBrowserOffline'
import { useConversationLive } from '../model/useConversationLive'
import { ChatUnavailable } from './ChatUnavailable'
import { ConnectionBanner } from './ConnectionBanner'
import { ConversationHeader } from './ConversationHeader'
import { MessageFeed, type MessageFeedHandle } from './MessageFeed'
import { TypingIndicator } from './TypingIndicator'
import styles from './Conversation.module.css'

export interface ConversationProps {
  chat: S['Chat']
  meId: number
}

/**
 * Экран переписки: шапка, баннер связи, лента, поле ввода. Монтируется заново для
 * каждого чата (key = chatId у страницы).
 */
export function Conversation({ chat, meId }: ConversationProps) {
  const chatId = chat.id
  const status = useConversationStore((s) => s.status)
  const networkDown = useConversationStore((s) => s.networkDown)
  const live = useRealtimeStatus()
  const browserOffline = useBrowserOffline()
  const feedRef = useRef<MessageFeedHandle>(null)
  // Начальное `connecting` (источник WS ещё не подключён) обрывом не считается: иначе в
  // сборке без WebSocket баннер висел бы всегда. Обрыв — `reconnecting` / `offline`,
  // браузер без сети или запрос, не дошедший до сервера.
  const showBanner = live === 'reconnecting' || live === 'offline' || browserOffline || networkDown

  useConversationLive(meId)

  // Открыть окно: с непрочитанными — вокруг указателя прочтения, иначе последние.
  useEffect(() => {
    const store = useConversationStore.getState()
    const current = getChat(chatId)
    void store.open(chatId, {
      unreadCount: current?.unread_count ?? 0,
      myLastReadId: current?.my_last_read_message_id ?? 0,
    })
    return () => useConversationStore.getState().close()
  }, [chatId])

  if (status === 'unavailable') return <ChatUnavailable />

  return (
    <section className={styles.pane} aria-label={chatTitle(chat)}>
      <ConversationHeader chat={chat} meId={meId} />
      {/* Поле при этом доступно: отправленное ждёт «отправляется» и уходит после восстановления */}
      {showBanner && <ConnectionBanner />}
      <MessageFeed ref={feedRef} chat={chat} meId={meId} />
      <Composer
        key={chatId}
        chatId={chatId}
        meId={meId}
        onSent={() => feedRef.current?.ownMessageSent()}
        top={<TypingIndicator chatId={chatId} meId={meId} />}
      />
    </section>
  )
}
