/**
 * Состояние неотправленного сообщения:
 * `queued` — ждёт очереди или связи, `sending` — запрос в пути, `failed` — не отправлено
 * (повтор — кнопкой, тем же `client_id`).
 */
export type PendingStatus = 'queued' | 'sending' | 'failed'

/** Своё сообщение, которое ещё не подтвердил сервер. */
export interface PendingMessage {
  /** Создаётся до первой попытки и не меняется между повторами. */
  clientId: string
  chatId: number
  text: string
  replyToId?: number
  status: PendingStatus
  /** Время ввода (ISO) — для разделителя дня и серии. */
  createdAt: string
  /** Текст ошибки сервера (422/409) — подсказка у пузыря. */
  error?: string
}

/** Загрузка края окна (старше или новее). */
export type EdgeStatus = 'idle' | 'loading' | 'error'

/** Состояние открытия чата. `unavailable` — 404 или нас удалили из группы. */
export type ConversationStatus = 'idle' | 'loading' | 'ready' | 'error' | 'unavailable'
