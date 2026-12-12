import { describe, expect, it } from 'vitest'
import { formatLastSeen } from './formatLastSeen'

// Местное время: 12 декабря 2026, 15:30.
const now = new Date(2026, 11, 12, 15, 30, 0)
const ago = (ms: number) => new Date(now.getTime() - ms)
const MIN = 60 * 1000

describe('formatLastSeen', () => {
  it('меньше минуты — только что (и время «из будущего»)', () => {
    expect(formatLastSeen(ago(0), now)).toBe('был(а) в сети только что')
    expect(formatLastSeen(ago(59 * 1000), now)).toBe('был(а) в сети только что')
    expect(formatLastSeen(ago(-5000), now)).toBe('был(а) в сети только что')
  })

  it('минуты со склонением до 59', () => {
    expect(formatLastSeen(ago(MIN), now)).toBe('был(а) в сети 1 минуту назад')
    expect(formatLastSeen(ago(2 * MIN), now)).toBe('был(а) в сети 2 минуты назад')
    expect(formatLastSeen(ago(5 * MIN), now)).toBe('был(а) в сети 5 минут назад')
    expect(formatLastSeen(ago(11 * MIN), now)).toBe('был(а) в сети 11 минут назад')
    expect(formatLastSeen(ago(21 * MIN), now)).toBe('был(а) в сети 21 минуту назад')
    expect(formatLastSeen(ago(34 * MIN), now)).toBe('был(а) в сети 34 минуты назад')
    expect(formatLastSeen(ago(59 * MIN + 59 * 1000), now)).toBe('был(а) в сети 59 минут назад')
  })

  it('сегодня и вчера — со временем', () => {
    expect(formatLastSeen(new Date(2026, 11, 12, 14, 5), now)).toBe('был(а) в сети сегодня в 14:05')
    expect(formatLastSeen(new Date(2026, 11, 12, 0, 1), now)).toBe('был(а) в сети сегодня в 00:01')
    expect(formatLastSeen(new Date(2026, 11, 11, 21, 40), now)).toBe('был(а) в сети вчера в 21:40')
  })

  it('в этом году — день и месяц, раньше — полная дата', () => {
    expect(formatLastSeen(new Date(2026, 10, 12, 10, 0), now)).toBe(
      'был(а) в сети 12 ноября в 10:00',
    )
    expect(formatLastSeen(new Date(2026, 0, 1, 9, 5), now)).toBe('был(а) в сети 1 января в 09:05')
    expect(formatLastSeen(new Date(2025, 10, 12, 10, 0), now)).toBe('был(а) в сети 12.11.2025')
  })

  it('строка ISO и мусор', () => {
    expect(formatLastSeen(ago(3 * MIN).toISOString(), now)).toBe('был(а) в сети 3 минуты назад')
    expect(formatLastSeen('не дата', now)).toBe('')
  })
})
