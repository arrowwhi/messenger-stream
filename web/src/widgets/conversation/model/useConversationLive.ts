// Живые события открытого чата через слой `shared/realtime` (Ф4).
//
// Стор чатов (список, непрочитанные, указатели прочтения) подписан на те же кадры сам;
// здесь — только окно переписки: новые сообщения, реакции, удаление из группы и
// догрузка после восстановления связи.

import { getConversation } from '@/entities/message'
import { useRealtimeEvent, useRealtimeReady } from '@/shared/realtime'

export function useConversationLive(chatId: number, meId: number): void {
  useRealtimeEvent('message.new', ({ message }) => {
    // Своё сообщение из другой вкладки или ответ по WS раньше REST — снимаем «отправляется».
    getConversation().receive(message, meId)
  })

  useRealtimeEvent('message.reaction', ({ chat_id, message_id, reactions }) => {
    getConversation().setReactions(chat_id, message_id, reactions)
  })

  useRealtimeEvent('chat.removed', ({ chat_id }) => {
    if (chat_id === chatId) getConversation().markUnavailable(chat_id)
  })

  useRealtimeReady((_ready, { recovered }) => {
    // События за время обрыва потеряны: догружаем хвост окна по REST.
    if (recovered) void getConversation().catchUp()
  })
}
