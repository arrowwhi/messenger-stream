import { useEffect, useState } from 'react'
import { useParams } from 'react-router'
import { isAborted, isApiError } from '@/api'
import { ensureChat, useChat } from '@/entities/chat'
import { useSessionStore } from '@/entities/session'
import { useRealtimeEvent } from '@/shared/realtime'
import { ChatUnavailable, Conversation, ConversationPlaceholder } from '@/widgets/conversation'

/** id чата из адреса: только положительное целое, иначе null. */
function parseChatId(raw: string | undefined): number | null {
  if (!raw || !/^[1-9]\d{0,15}$/.test(raw)) return null
  const id = Number(raw)
  return Number.isSafeInteger(id) ? id : null
}

type LoadState = 'loading' | 'error' | 'unavailable'

/** Чат по id: берётся из стора чатов, при прямой ссылке — догружается. */
function ChatScreen({ chatId, meId }: { chatId: number; meId: number }) {
  const chat = useChat(chatId)
  const known = chat !== undefined
  const [load, setLoad] = useState<{ state: LoadState; attempt: number }>({
    state: 'loading',
    attempt: 0,
  })

  // Нас удалили из группы или мы вышли: стор чатов убирает чат сам, а экран
  // показывает «Чат недоступен», не пытаясь загрузить его снова.
  useRealtimeEvent('chat.removed', ({ chat_id }) => {
    if (chat_id === chatId) setLoad((s) => ({ ...s, state: 'unavailable' }))
  })

  useEffect(() => {
    if (known || load.state === 'unavailable') return
    let active = true
    ensureChat(chatId).catch((e: unknown) => {
      if (!active || isAborted(e)) return
      const unavailable = isApiError(e, 'not_found') || isApiError(e, 'forbidden')
      setLoad((s) => ({ ...s, state: unavailable ? 'unavailable' : 'error' }))
    })
    return () => {
      active = false
    }
  }, [chatId, known, load.attempt, load.state])

  if (load.state === 'unavailable') return <ChatUnavailable />
  if (chat) return <Conversation key={chatId} chat={chat} meId={meId} />
  if (load.state === 'error') {
    return (
      <ConversationPlaceholder
        onRetry={() => setLoad((s) => ({ state: 'loading', attempt: s.attempt + 1 }))}
      />
    )
  }
  return <ConversationPlaceholder />
}

/** /chats/:chatId — переписка. */
export function ChatPage() {
  const { chatId: raw } = useParams()
  const chatId = parseChatId(raw)
  const meId = useSessionStore((s) => s.user?.id ?? null)

  if (chatId === null) return <ChatUnavailable />
  if (meId === null) return <ConversationPlaceholder />
  return <ChatScreen key={chatId} chatId={chatId} meId={meId} />
}
