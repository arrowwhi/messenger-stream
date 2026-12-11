// Даты и время в ленте переписки.
//
// Свои форматтеры, отдельно от `shared/lib/formatChatTime` списка чатов: в ленте другие
// правила — разделитель дня словами («Сегодня», «12 декабря»), а у пузыря всегда «14:32».

const timeFormat = new Intl.DateTimeFormat('ru-RU', { hour: '2-digit', minute: '2-digit' })
const dayMonthFormat = new Intl.DateTimeFormat('ru-RU', { day: 'numeric', month: 'long' })
const fullDateFormat = new Intl.DateTimeFormat('ru-RU', {
  day: 'numeric',
  month: 'long',
  year: 'numeric',
})

/** Время у пузыря: «14:32» (местное время). */
export function formatMessageTime(iso: string): string {
  return timeFormat.format(new Date(iso))
}

/** Ключ календарного дня в местном времени — для сравнения «тот же день». */
export function dayKey(date: Date): string {
  return `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`
}

/**
 * Подпись разделителя дня: «Сегодня», «Вчера», «12 декабря»; в прошлых годах —
 * «12 декабря 2025» (без «г.», который добавляет Intl).
 */
export function formatDayLabel(iso: string, now: Date = new Date()): string {
  const date = new Date(iso)
  if (dayKey(date) === dayKey(now)) return 'Сегодня'
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1)
  if (dayKey(date) === dayKey(yesterday)) return 'Вчера'
  if (date.getFullYear() === now.getFullYear()) return dayMonthFormat.format(date)
  return fullDateFormat.format(date).replace(/\s*г\.?$/, '')
}
