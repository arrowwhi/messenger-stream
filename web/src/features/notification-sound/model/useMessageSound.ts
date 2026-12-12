// Звук нового сообщения для подписки на `message.new` (features/message-notifications):
// разблокировка автовоспроизведения на первый жест, координатор вкладок и правило звука.

import { useCallback, useEffect, useLayoutEffect, useRef } from 'react'
import { useMatch } from 'react-router'
import { canPlaySound } from '@/features/notifications'
import { installAudioUnlock } from '../lib/audioContext'
import { shouldPlayMessageSound } from '../lib/shouldPlayMessageSound'
import { playMessageSound } from '../lib/tone'
import { acquireSoundCoordinator, handleMessageSound } from './coordinator'

export interface IncomingMessageForSound {
  id: number
  chat_id: number
  author_id: number
  kind: 'text' | 'system'
}

/** Возвращает обработчик нового сообщения: решает, играть ли сигнал, и играет. */
export function useMessageSound(): (message: IncomingMessageForSound, meId: number | null) => void {
  const match = useMatch('/chats/:chatId/*')
  const raw = match?.params.chatId
  const openChatId = raw && /^\d+$/.test(raw) ? Number(raw) : null
  const openChatRef = useRef(openChatId)
  useLayoutEffect(() => {
    openChatRef.current = openChatId
  })

  useEffect(() => installAudioUnlock(), [])
  useEffect(() => acquireSoundCoordinator(), [])

  return useCallback((message: IncomingMessageForSound, meId: number | null) => {
    handleMessageSound({
      messageId: message.id,
      decide: () =>
        shouldPlayMessageSound({
          authorId: message.author_id,
          meId,
          kind: message.kind,
          chatId: message.chat_id,
          openChatId: openChatRef.current,
          soundEnabled: canPlaySound(),
          pageHidden: document.hidden,
          windowFocused: document.hasFocus(),
        }),
      play: () => void playMessageSound(),
    })
  }, [])
}
