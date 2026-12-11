import { describe, expect, it } from 'vitest'
import type { S } from '@/api'
import type { PendingMessage } from '../model/types'
import { buildFeed, SERIES_GAP_MS, type FeedRow } from './buildFeed'
import { dayKey, formatDayLabel } from './formatDate'

const ME = 1
const NOW = new Date(2026, 11, 11, 18, 0)

function at(hours: number, minutes = 0, dayOffset = 0): string {
  return new Date(2026, 11, 11 + dayOffset, hours, minutes).toISOString()
}

function msg(id: number, authorId: number, createdAt: string, extra: Partial<S['Message']> = {}) {
  return {
    id,
    chat_id: 10,
    author_id: authorId,
    kind: 'text',
    text: `m${id}`,
    reply_to: null,
    system: null,
    reactions: [],
    client_id: null,
    created_at: createdAt,
    ...extra,
  } satisfies S['Message']
}

function pending(clientId: string, createdAt: string, extra: Partial<PendingMessage> = {}) {
  return {
    clientId,
    chatId: 10,
    text: clientId,
    status: 'queued',
    createdAt,
    ...extra,
  } satisfies PendingMessage
}

const opts = { meId: ME, unreadAfterId: null, othersLastReadId: 0, now: NOW }

function shape(rows: FeedRow[]): string[] {
  return rows.map((row) => {
    if (row.type === 'message') {
      return `${row.message.id ?? row.message.clientId}${row.first ? '<' : ''}${row.last ? '>' : ''}`
    }
    if (row.type === 'day') return `[${row.label}]`
    return row.type
  })
}

describe('buildFeed', () => {
  it('серии: один автор подряд с паузой не больше 5 минут', () => {
    const items = [
      msg(1, 2, at(10, 0)),
      msg(2, 2, at(10, 4)),
      msg(3, 2, at(10, 10)), // пауза 6 минут — новая серия
      msg(4, 3, at(10, 11)), // другой автор
    ]
    expect(shape(buildFeed(items, [], opts))).toEqual(['[Сегодня]', '1<', '2>', '3<>', '4<>'])
    expect(SERIES_GAP_MS).toBe(5 * 60 * 1000)
  })

  it('разделители дней прерывают серию', () => {
    const items = [msg(1, 2, at(23, 58, -1)), msg(2, 2, at(0, 1))]
    expect(shape(buildFeed(items, [], opts))).toEqual(['[Вчера]', '1<>', '[Сегодня]', '2<>'])
  })

  it('системное сообщение прерывает серию', () => {
    const items = [
      msg(1, 2, at(10, 0)),
      msg(2, 2, at(10, 1), { kind: 'system', text: null }),
      msg(3, 2, at(10, 2)),
    ]
    expect(shape(buildFeed(items, [], opts))).toEqual(['[Сегодня]', '1<>', 'system', '3<>'])
  })

  it('«Непрочитанные» — перед первым чужим после указателя', () => {
    const items = [
      msg(1, 2, at(10)),
      msg(2, ME, at(10, 1)),
      msg(3, ME, at(10, 2)),
      msg(4, 2, at(10, 3)),
    ]
    const rows = buildFeed(items, [], { ...opts, unreadAfterId: 1 })
    expect(shape(rows)).toEqual(['[Сегодня]', '1<>', '2<', '3>', 'unread', '4<>'])
  })

  it('статусы своих: прочитано до указателя собеседников, дальше — отправлено', () => {
    const items = [msg(1, ME, at(10)), msg(2, ME, at(10, 1)), msg(3, 2, at(10, 2))]
    const rows = buildFeed(items, [], { ...opts, othersLastReadId: 1 })
    const statuses = rows.flatMap((r) => (r.type === 'message' ? [r.message.status] : []))
    expect(statuses).toEqual(['read', 'sent', null])
  })

  it('неотправленные — в конце в порядке ввода, со статусами и цитатой', () => {
    const reply = { id: 1, author_id: 2, text: 'm1' }
    const rows = buildFeed(
      [msg(1, 2, at(10))],
      [
        pending('a', at(10, 1), { status: 'sending' }),
        pending('b', at(10, 2), { status: 'failed', error: 'x' }),
        pending('c', at(10, 3), { status: 'sent', replyToId: 1, replyTo: reply }),
      ],
      opts,
    )
    const own = rows.flatMap((r) => (r.type === 'message' && r.message.own ? [r.message] : []))
    expect(own.map((m) => [m.clientId, m.status, m.key])).toEqual([
      ['a', 'sending', 'c:a'],
      ['b', 'failed', 'c:b'],
      ['c', 'sent', 'c:c'],
    ])
    expect(own[2]?.replyTo).toBe(reply)
  })

  it('неотправленное, уже пришедшее в окно, второй раз не рисуется', () => {
    const rows = buildFeed(
      [msg(5, ME, at(10), { client_id: 'a' })],
      [pending('a', at(10)), pending('b', at(10, 1))],
      opts,
    )
    expect(shape(rows)).toEqual(['[Сегодня]', '5<', 'b>'])
    expect(rows.filter((r) => r.key === 'c:a')).toHaveLength(1)
  })
})

describe('formatDayLabel', () => {
  it('Сегодня, Вчера, дата, дата с годом', () => {
    expect(formatDayLabel(at(9), NOW)).toBe('Сегодня')
    expect(formatDayLabel(at(9, 0, -1), NOW)).toBe('Вчера')
    expect(formatDayLabel(new Date(2026, 2, 5, 12).toISOString(), NOW)).toBe('5 марта')
    expect(formatDayLabel(new Date(2025, 11, 12, 12).toISOString(), NOW)).toBe('12 декабря 2025')
  })

  it('dayKey — календарный день в местном времени', () => {
    expect(dayKey(new Date(2026, 0, 1, 0, 0))).toBe(dayKey(new Date(2026, 0, 1, 23, 59)))
    expect(dayKey(new Date(2026, 0, 1))).not.toBe(dayKey(new Date(2026, 0, 2)))
  })
})
