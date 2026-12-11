// Отправка сообщений: поле ввода, оптимистичная очередь с повторами, черновики, ответ.

import { clearAllDrafts } from './lib/drafts'
import { clearAllReplies } from './model/replyDraft'
import { resetSendQueue } from './model/sendQueue'

export { Composer } from './ui/Composer'
export type { ComposerProps } from './ui/Composer'
export { MESSAGE_MAX_LENGTH, retryMessage, sendMessage } from './model/sendQueue'
export { cancelReply, startReply, useReplyDraft } from './model/replyDraft'

/** Выход из сессии: стереть черновики, ответы и неотправленные (вызывается из sessionEffects). */
export function resetSendState(): void {
  clearAllDrafts()
  clearAllReplies()
  resetSendQueue()
}
