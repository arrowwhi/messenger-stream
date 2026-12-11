// Строки ленты из загруженного окна и неотправленных сообщений: разделители дней,
// разделитель «Непрочитанные сообщения», серии пузырей и статусы своих сообщений.

import type { S } from '@/api'
import type { PendingMessage } from '../model/types'
import { dayKey, formatDayLabel } from './formatDate'

/** Сообщения одного автора подряд с паузой не больше этой — одна серия. */
export const SERIES_GAP_MS = 5 * 60 * 1000

/** Статус своего сообщения; у чужих — null. */
export type DeliveryStatus = 'sending' | 'sent' | 'read' | 'failed'

/** Текстовое сообщение в ленте: с сервера или ещё не отправленное. */
export interface FeedMessage {
  /** Ключ строки: по `client_id`, чтобы пузырь не пересоздавался после отправки. */
  key: string
  /** id с сервера; у неотправленного — null. */
  id: number | null
  clientId: string | null
  authorId: number
  text: string
  replyTo: S['ReplyPreview'] | null
  reactions: S['Reaction'][]
  createdAt: string
  own: boolean
  status: DeliveryStatus | null
  /** Текст ошибки неотправленного (для подсказки). */
  error?: string
}

export type FeedRow =
  | { type: 'day'; key: string; label: string }
  | { type: 'unread'; key: string }
  | { type: 'system'; key: string; message: S['Message'] }
  | {
      type: 'message'
      key: string
      message: FeedMessage
      /** Первое в серии: над ним имя автора (чужое, в группе). */
      first: boolean
      /** Последнее в серии: хвост пузыря и аватар. */
      last: boolean
    }

export interface BuildFeedOptions {
  meId: number
  /**
   * Указатель прочтения на момент открытия чата: разделитель «Непрочитанные сообщения»
   * ставится перед первым чужим сообщением с id больше него. null — без разделителя.
   */
  unreadAfterId: number | null
  /** `Chat.others_last_read_message_id`: своё с id ≤ него — «прочитано». */
  othersLastReadId: number
  now?: Date
}

function messageKey(m: { id: number; client_id: string | null }): string {
  return m.client_id ? `c:${m.client_id}` : `m:${m.id}`
}

function fromServer(m: S['Message'], opts: BuildFeedOptions): FeedMessage {
  const own = m.author_id === opts.meId
  return {
    key: messageKey(m),
    id: m.id,
    clientId: m.client_id,
    authorId: m.author_id,
    text: m.text ?? '',
    replyTo: m.reply_to,
    reactions: m.reactions,
    createdAt: m.created_at,
    own,
    status: own ? (m.id <= opts.othersLastReadId ? 'read' : 'sent') : null,
  }
}

function fromPending(p: PendingMessage, meId: number): FeedMessage {
  return {
    key: `c:${p.clientId}`,
    id: null,
    clientId: p.clientId,
    authorId: meId,
    text: p.text,
    replyTo: p.replyTo ?? null,
    reactions: [],
    createdAt: p.createdAt,
    own: true,
    status: p.status === 'failed' ? 'failed' : p.status === 'sent' ? 'sent' : 'sending',
    error: p.error,
  }
}

/**
 * Строки ленты по порядку: окно `items` (по возрастанию id), затем неотправленные `pending`
 * в порядке ввода. Серия — один автор, один календарный день, не больше 5 минут между
 * соседями; системное сообщение и разделители серию прерывают.
 */
export function buildFeed(
  items: readonly S['Message'][],
  pending: readonly PendingMessage[],
  opts: BuildFeedOptions,
): FeedRow[] {
  const now = opts.now ?? new Date()
  const rows: FeedRow[] = []
  let lastDay: string | null = null
  let unreadPlaced = opts.unreadAfterId === null
  // Индекс последней строки-сообщения текущей серии (чтобы снять у неё признак last).
  let prev: { index: number; authorId: number; time: number } | null = null

  const pushDay = (iso: string) => {
    const key = dayKey(new Date(iso))
    if (key === lastDay) return
    lastDay = key
    rows.push({ type: 'day', key: `day:${key}`, label: formatDayLabel(iso, now) })
    prev = null
  }

  const pushMessage = (message: FeedMessage) => {
    const time = Date.parse(message.createdAt)
    const continues =
      prev !== null && prev.authorId === message.authorId && time - prev.time <= SERIES_GAP_MS
    if (continues && prev) {
      const before = rows[prev.index]
      if (before?.type === 'message') rows[prev.index] = { ...before, last: false }
    }
    rows.push({ type: 'message', key: message.key, message, first: !continues, last: true })
    prev = { index: rows.length - 1, authorId: message.authorId, time }
  }

  for (const m of items) {
    pushDay(m.created_at)
    if (!unreadPlaced && m.author_id !== opts.meId && m.id > (opts.unreadAfterId ?? 0)) {
      unreadPlaced = true
      rows.push({ type: 'unread', key: 'unread' })
      prev = null
    }
    if (m.kind === 'system') {
      rows.push({ type: 'system', key: messageKey(m), message: m })
      prev = null
      continue
    }
    pushMessage(fromServer(m, opts))
  }

  // Неотправленное, которое уже есть в окне (пришло загрузкой истории раньше, чем его
  // сняли из очереди), второй раз не рисуем: иначе два пузыря с одним ключом.
  const delivered = new Set<string>()
  for (const m of items) if (m.client_id) delivered.add(m.client_id)

  for (const p of pending) {
    if (delivered.has(p.clientId)) continue
    pushDay(p.createdAt)
    pushMessage(fromPending(p, opts.meId))
  }

  return rows
}
