// Живые события открытого чата через слой `shared/realtime` (Ф4).
//
// Стор чатов (список, непрочитанные, указатели прочтения) подписан на те же кадры сам;
// здесь — только окно переписки: новые сообщения, реакции и догрузка после
// восстановления связи. Удаление из группы (`chat.removed`) обрабатывает страница чата.

import { getConversation } from '@/entities/message'
import { receiveReactions } from '@/features/react-to-message'
import { useRealtimeEvent, useRealtimeReady } from '@/shared/realtime'

export function useConversationLive(meId: number): void {
  useRealtimeEvent('message.new', ({ message }) => {
    // Своё сообщение из другой вкладки или ответ по WS раньше REST — снимаем «отправляется».
    getConversation().receive(message, meId)
  })

  useRealtimeEvent('message.reaction', ({ chat_id, message_id, reactions }) => {
    // Серверное значение заменяет показанное, в том числе оптимистичное.
    receiveReactions(chat_id, message_id, reactions)
  })

  useRealtimeReady((_ready, { recovered }) => {
    // События за время обрыва потеряны: догружаем хвост окна по REST.
    if (recovered) void getConversation().catchUp()
  })
}
