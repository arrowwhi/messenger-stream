// Подпись «был(а) в сети …» в шапке личного чата (DESIGN.md, раздел B), в местном
// часовом поясе: меньше минуты — «только что»; до часа — «N минут назад»; сегодня и вчера
// — со временем; в этом году — «12 ноября в 10:00»; раньше — «12.11.2025».

const MONTHS = [
  'января',
  'февраля',
  'марта',
  'апреля',
  'мая',
  'июня',
  'июля',
  'августа',
  'сентября',
  'октября',
  'ноября',
  'декабря',
] as const
const MINUTE_MS = 60 * 1000
const DAY_MS = 24 * 60 * MINUTE_MS
const PREFIX = 'был(а) в сети'

function pad(n: number): string {
  return String(n).padStart(2, '0')
}

function dayStart(d: Date): number {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

/** «1 минуту», «3 минуты», «5 минут», «21 минуту». */
function minutes(n: number): string {
  const mod10 = n % 10
  const mod100 = n % 100
  let word = 'минут'
  if (mod10 === 1 && mod100 !== 11) word = 'минуту'
  else if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) word = 'минуты'
  return `${n} ${word}`
}

/** Подпись «был(а) в сети …»; пустая строка — дата не разбирается. */
export function formatLastSeen(value: string | Date, now: Date = new Date()): string {
  const date = value instanceof Date ? value : new Date(value)
  if (Number.isNaN(date.getTime())) return ''

  // Часы сервера чуть впереди — тоже «только что».
  const diff = now.getTime() - date.getTime()
  if (diff < MINUTE_MS) return `${PREFIX} только что`
  if (diff < 60 * MINUTE_MS) return `${PREFIX} ${minutes(Math.floor(diff / MINUTE_MS))} назад`

  const time = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  // Округление сглаживает переход на летнее время (сутки по 23 и 25 часов).
  const days = Math.round((dayStart(now) - dayStart(date)) / DAY_MS)
  if (days <= 0) return `${PREFIX} сегодня в ${time}`
  if (days === 1) return `${PREFIX} вчера в ${time}`
  if (date.getFullYear() === now.getFullYear()) {
    return `${PREFIX} ${date.getDate()} ${MONTHS[date.getMonth()]} в ${time}`
  }
  return `${PREFIX} ${pad(date.getDate())}.${pad(date.getMonth() + 1)}.${date.getFullYear()}`
}

const HOUR_MS = 60 * MINUTE_MS
/** Дальше этого короткая подпись не показывается. */
const SHORT_MAX_MS = 7 * DAY_MS

/**
 * Короткая подпись для плашки на аватаре в списке чатов: «сейчас» (меньше минуты, и
 * время «из будущего»), «5 мин», «3 ч», «2 д». Пустая строка — старше 7 суток или дата не
 * разбирается.
 */
export function formatLastSeenShort(value: string | Date, now: Date = new Date()): string {
  const date = value instanceof Date ? value : new Date(value)
  if (Number.isNaN(date.getTime())) return ''

  const diff = now.getTime() - date.getTime()
  if (diff < MINUTE_MS) return 'сейчас'
  if (diff < HOUR_MS) return `${Math.floor(diff / MINUTE_MS)} мин`
  if (diff < DAY_MS) return `${Math.floor(diff / HOUR_MS)} ч`
  if (diff <= SHORT_MAX_MS) return `${Math.floor(diff / DAY_MS)} д`
  return ''
}
