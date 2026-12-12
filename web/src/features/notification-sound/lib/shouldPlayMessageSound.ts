// Правило звука нового сообщения — чистая функция (тестируется без браузера).

export interface MessageSoundInput {
  authorId: number
  meId: number | null
  kind: 'text' | 'system'
  chatId: number
  /** Чат, открытый сейчас на экране (`/chats/:chatId`), или `null`. */
  openChatId: number | null
  /** `canPlaySound()`: переключатель «Звук» включён. */
  soundEnabled: boolean
  /** `document.hidden` */
  pageHidden: boolean
  /** `document.hasFocus()` */
  windowFocused: boolean
}

/**
 * Играть ли сигнал: сообщение чужое и текстовое, «Звук» включён, и пользователь его не
 * видит — вкладка скрыта, окно не в фокусе или открыт другой чат. На открытый чат в
 * видимой вкладке в фокусе — тишина.
 */
export function shouldPlayMessageSound(input: MessageSoundInput): boolean {
  if (input.meId === null || input.authorId === input.meId) return false
  if (input.kind !== 'text' || !input.soundEnabled) return false
  const inactive = input.pageHidden || !input.windowFocused
  return inactive || input.openChatId !== input.chatId
}
