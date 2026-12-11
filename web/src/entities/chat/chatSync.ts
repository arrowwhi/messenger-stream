// Подписка хранилища чатов на живые события (shared/realtime). Запускается один раз на
// открытую сессию из app/session/sessionEffects.ts; остановка — при выходе.

import { useSessionStore } from '@/entities/session'
import { realtime } from '@/shared/realtime'
import {
  applyCall,
  applyMessage,
  applyRead,
  loadFirst,
  removeChat,
  upsertChat,
  useChatsStore,
} from './chatStore'

function meId(): number | null {
  return useSessionStore.getState().user?.id ?? null
}

let stopSync: (() => void) | null = null

/**
 * Подписать хранилище на `message.new`, `chat.read`, `chat.created|updated|removed`,
 * `call.summary` и `ready`. Повторный вызов без остановки ничего не делает.
 * Возвращает остановку.
 */
export function startChatsSync(): () => void {
  if (stopSync) return stopSync
  const unsubscribers = [
    realtime.on('message.new', ({ message }) => applyMessage(message, meId())),
    realtime.on('chat.read', ({ chat_id, user_id, last_read_message_id }) =>
      applyRead(chat_id, user_id, last_read_message_id, meId()),
    ),
    realtime.on('chat.created', ({ chat }) => upsertChat(chat)),
    realtime.on('chat.updated', ({ chat }) => upsertChat(chat)),
    realtime.on('chat.removed', ({ chat_id }) => removeChat(chat_id)),
    realtime.on('call.summary', ({ chat_id, call }) => applyCall(chat_id, call)),
    realtime.onReady((ready, { recovered }) => {
      // После обрыва пропущенное перечитывается по REST (PROTOCOL.md §2); список, который
      // ещё не загружался, загрузит сам экран.
      if (recovered && useChatsStore.getState().status !== 'idle') void loadFirst()
      for (const call of ready.calls) applyCall(call.chat_id, call)
    }),
  ]
  const stop = () => {
    for (const unsubscribe of unsubscribers) unsubscribe()
    if (stopSync === stop) stopSync = null
  }
  stopSync = stop
  return stop
}
