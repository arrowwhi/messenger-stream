// Содержимое уведомления о новом сообщении — чистые функции (тестируются без браузера).

/** Длина тела уведомления, символов (кодовых точек). */
export const NOTIFICATION_BODY_MAX = 100

/** Обрезать до `max` символов (по кодовым точкам, эмодзи не рвутся) с многоточием. */
export function truncate(text: string, max = NOTIFICATION_BODY_MAX): string {
  const chars = Array.from(text.replace(/\s+/g, ' ').trim())
  if (chars.length <= max) return chars.join('')
  return `${chars
    .slice(0, max - 1)
    .join('')
    .trimEnd()}…`
}

export interface NotificationInput {
  chatType: 'direct' | 'group'
  chatTitle: string
  authorName: string
  text: string
}

/** Заголовок — название чата; тело — текст, в группе «Имя: текст». */
export function notificationContent(input: NotificationInput): { title: string; body: string } {
  const body = input.chatType === 'group' ? `${input.authorName}: ${input.text}` : input.text
  return { title: input.chatTitle, body: truncate(body) }
}

/** Тег уведомления: новое из того же чата заменяет прежнее, а не копится. */
export function notificationTag(chatId: number): string {
  return `chat-${chatId}`
}

export interface NotifyDecisionInput {
  authorId: number
  meId: number | null
  kind: 'text' | 'system'
  /** `document.hidden || !document.hasFocus()` */
  pageInactive: boolean
  /** `canNotify()`: пользователь не выключил и браузер разрешил. */
  allowed: boolean
}

/**
 * Показывать ли уведомление: сообщение не моё и текстовое (системные — «Анна добавила
 * Олега», звонки — не пишем: о звонках уведомляет слой звонков), вкладка скрыта или
 * окно не в фокусе, уведомления разрешены.
 */
export function shouldNotify(input: NotifyDecisionInput): boolean {
  return (
    input.meId !== null &&
    input.authorId !== input.meId &&
    input.kind === 'text' &&
    input.pageInactive &&
    input.allowed
  )
}
