// Что показать в строке списка чатов: превью, статус своего сообщения, подпись для
// экранного диктора. Без React — чистые функции над Chat и именами.

import type { S } from '@/api'
import { chatTitle, isMissedCallFor, systemEventText, systemEventUserIds } from '@/entities/chat'
import { CALLS_ENABLED } from '@/shared/config/features'
import { formatChatTime } from '@/shared/lib/formatChatTime'

type NameOf = (userId: number) => string | undefined

export type PreviewKind = 'typing' | 'call' | 'missed' | 'text' | 'system' | 'empty'

export interface ChatPreview {
  kind: PreviewKind
  /** Префикс автора: «Вы» или имя в группе (без двоеточия). */
  author?: string
  text: string
}

/** Первое слово имени: «Анна Смирнова» → «Анна». */
export function firstName(name: string): string {
  return name.trim().split(/\s+/)[0] ?? name
}

/** «1 участник», «3 участника», «5 участников». */
function plural(n: number, one: string, few: string, many: string): string {
  const mod10 = n % 10
  const mod100 = n % 100
  if (mod10 === 1 && mod100 !== 11) return one
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return few
  return many
}

/**
 * «печатает…» для личного чата; в группе — по DESIGN.md §2.2: «Анна печатает…»,
 * «Анна и Олег печатают…», «Печатают 3 участника».
 */
export function typingText(chatType: S['Chat']['type'], userIds: number[], nameOf: NameOf): string {
  if (chatType === 'direct' || userIds.length === 0) return 'печатает…'
  if (userIds.length >= 3) {
    return `Печатают ${userIds.length} ${plural(userIds.length, 'участник', 'участника', 'участников')}`
  }
  const names = userIds.map((id) => firstName(nameOf(id) ?? 'Участник'))
  return names.length === 1 ? `${names[0]} печатает…` : `${names[0]} и ${names[1]} печатают…`
}

/**
 * Превью по приоритету: «печатает…» → «Идёт звонок» → «Пропущенный звонок» →
 * текст («Вы: …», в группе «Имя: …») → текст системного события.
 * Строки звонков — только при включённых звонках (CALLS_ENABLED); без них — обычное
 * превью последнего сообщения.
 */
export function chatPreview(
  chat: S['Chat'],
  ctx: { meId: number | null; typingUserIds: number[]; nameOf: NameOf },
): ChatPreview {
  const { meId, typingUserIds, nameOf } = ctx
  if (typingUserIds.length > 0) {
    return { kind: 'typing', text: typingText(chat.type, typingUserIds, nameOf) }
  }
  if (CALLS_ENABLED && chat.call) return { kind: 'call', text: 'Идёт звонок' }

  const message = chat.last_message
  if (!message) return { kind: 'empty', text: 'Сообщений пока нет' }
  if (CALLS_ENABLED && isMissedCallFor(message, meId))
    return { kind: 'missed', text: 'Пропущенный звонок' }
  if (message.kind === 'system') {
    return {
      kind: 'system',
      text: systemEventText(message, { meId, chatType: chat.type, nameOf }),
    }
  }

  const text = message.text ?? ''
  if (message.author_id === meId) return { kind: 'text', author: 'Вы', text }
  if (chat.type === 'group') {
    return { kind: 'text', author: firstName(nameOf(message.author_id) ?? 'Участник'), text }
  }
  return { kind: 'text', text }
}

/** Статус своего последнего текстового сообщения; null — последнее не моё. */
export function ownMessageStatus(chat: S['Chat'], meId: number | null): 'sent' | 'read' | null {
  const message = chat.last_message
  if (!message || message.kind !== 'text' || meId === null || message.author_id !== meId) {
    return null
  }
  return message.id > chat.others_last_read_message_id ? 'sent' : 'read'
}

/** Время строки: последнего сообщения, у пустого чата — создания. */
export function chatTime(chat: S['Chat'], now?: Date): string {
  return formatChatTime(chat.last_message?.created_at ?? chat.created_at, now)
}

/**
 * Подпись строки для экранного диктора, например
 * «Анна Смирнова, был(а) в сети 5 минут назад, 2 непрочитанных, Вы: Тогда до субботы,
 * 14:32, прочитано».
 */
export function chatAriaLabel(
  chat: S['Chat'],
  preview: ChatPreview,
  status: 'sent' | 'read' | null,
  time: string,
  /** Статус собеседника личного чата: «в сети», «был(а) в сети …» или пусто. */
  presence = '',
): string {
  const parts = [chatTitle(chat)]
  if (presence) parts.push(presence)
  if (chat.unread_count > 0) {
    const n = chat.unread_count
    parts.push(`${n} ${plural(n, 'непрочитанное', 'непрочитанных', 'непрочитанных')}`)
  }
  parts.push(preview.author ? `${preview.author}: ${preview.text}` : preview.text)
  if (time) parts.push(time)
  if (status) parts.push(status === 'read' ? 'прочитано' : 'отправлено')
  return parts.join(', ')
}

/** Id пользователей, чьи имена нужны строке (автор в группе, участники события). */
export function previewUserIds(chat: S['Chat'], typingUserIds: number[]): number[] {
  const ids = [...typingUserIds]
  const message = chat.last_message
  if (!message) return ids
  if (message.kind === 'system') ids.push(...systemEventUserIds(message))
  else if (chat.type === 'group') ids.push(message.author_id)
  return ids
}
