// Отправка сообщений: поле ввода, оптимистичная очередь с повторами, черновики.

import { clearAllDrafts } from './lib/drafts'
import { resetSendQueue } from './model/sendQueue'

export { Composer } from './ui/Composer'
export type { ComposerProps } from './ui/Composer'
export { MESSAGE_MAX_LENGTH, retryMessage, sendMessage } from './model/sendQueue'
export { useResumeSending } from './model/useResumeSending'

/** Выход из сессии: стереть черновики и неотправленные (вызывается из sessionEffects). */
export function resetSendState(): void {
  clearAllDrafts()
  resetSendQueue()
}
