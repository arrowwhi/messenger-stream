import type { S } from '@/api'

/**
 * Состояние неотправленного сообщения:
 * `queued` — ждёт очереди или связи, `sending` — запрос в пути, `failed` — не отправлено
 * (повтор — кнопкой, тем же `client_id`), `sent` — сервер принял, но в окне сообщения
 * ещё нет (окно грузится или оторвано от конца); снимается, когда оно попадёт в окно.
 */
export type PendingStatus = 'queued' | 'sending' | 'failed' | 'sent'

/** Своё сообщение, которое ещё не подтвердил сервер. */
export interface PendingMessage {
  /** Создаётся до первой попытки и не меняется между повторами. */
  clientId: string
  chatId: number
  text: string
  replyToId?: number
  /** Цитата для оптимистичного пузыря: показывается сразу, до ответа сервера. */
  replyTo?: S['ReplyPreview']
  status: PendingStatus
  /** Время ввода (ISO) — для разделителя дня и серии. */
  createdAt: string
  /**
   * Текст ошибки сервера (422/409) — подсказка у пузыря. Есть — ошибка постоянная, очередь
   * чата идёт дальше; нет у `failed` — временная (5xx, 429), очередь чата стоит за ним.
   */
  error?: string
}

/** Загрузка края окна (старше или новее). */
export type EdgeStatus = 'idle' | 'loading' | 'error'

/** Состояние открытия чата. `unavailable` — 404 или нас удалили из группы. */
export type ConversationStatus = 'idle' | 'loading' | 'ready' | 'error' | 'unavailable'
