// Время в списке чатов (DESIGN.md §2.2, «время или дата справа»), в местном часовом поясе:
// сегодня — «14:32», вчера — «Вчера», в пределах недели — «Пн», раньше — «12.11»,
// в другом году — «12.11.25».

const WEEKDAYS = ['Вс', 'Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб'] as const
const DAY_MS = 24 * 60 * 60 * 1000

function pad(n: number): string {
  return String(n).padStart(2, '0')
}

/** Полночь дня даты в местном времени — для подсчёта календарных дней. */
function dayStart(d: Date): number {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

/** Короткая метка времени; пустая строка — дата не разбирается. */
export function formatChatTime(value: string | Date, now: Date = new Date()): string {
  const date = value instanceof Date ? value : new Date(value)
  if (Number.isNaN(date.getTime())) return ''

  // Округление сглаживает переход на летнее время (сутки по 23 и 25 часов).
  const days = Math.round((dayStart(now) - dayStart(date)) / DAY_MS)
  // Сегодня и «в будущем» (часы сервера чуть впереди) — время.
  if (days <= 0) return `${pad(date.getHours())}:${pad(date.getMinutes())}`
  if (days === 1) return 'Вчера'
  if (days < 7) return WEEKDAYS[date.getDay()] ?? ''
  const dayMonth = `${pad(date.getDate())}.${pad(date.getMonth() + 1)}`
  if (date.getFullYear() === now.getFullYear()) return dayMonth
  return `${dayMonth}.${pad(date.getFullYear() % 100)}`
}
