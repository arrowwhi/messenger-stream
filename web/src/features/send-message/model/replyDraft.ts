// Ответ, который сейчас набирается: по чату, только в памяти вкладки. Ставится действием
// «Ответить» у сообщения, снимается крестиком, Escape в поле и после отправки.

import { create } from 'zustand'
import type { S } from '@/api'

type ReplyPreview = S['ReplyPreview']

const useReplyDraftStore = create<{ byChat: Record<number, ReplyPreview> }>()(() => ({
  byChat: {},
}))

/** Ответ на сообщение в чате: панель над полем и `reply_to_id` при отправке. */
export function startReply(chatId: number, preview: ReplyPreview): void {
  useReplyDraftStore.setState((s) => ({ byChat: { ...s.byChat, [chatId]: preview } }))
}

export function cancelReply(chatId: number): void {
  if (!useReplyDraftStore.getState().byChat[chatId]) return
  useReplyDraftStore.setState((s) => {
    const byChat = { ...s.byChat }
    delete byChat[chatId]
    return { byChat }
  })
}

/** Набираемый ответ в чате; null — без ответа. */
export function useReplyDraft(chatId: number): ReplyPreview | null {
  return useReplyDraftStore((s) => s.byChat[chatId] ?? null)
}

/** Выход из сессии. */
export function clearAllReplies(): void {
  useReplyDraftStore.setState({ byChat: {} })
}
