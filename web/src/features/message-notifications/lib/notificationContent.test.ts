import { describe, expect, it } from 'vitest'
import {
  NOTIFICATION_BODY_MAX,
  notificationContent,
  notificationTag,
  shouldNotify,
  truncate,
} from './notificationContent'

describe('truncate', () => {
  it('короткий текст не трогает, пробелы и переводы строк схлопывает', () => {
    expect(truncate('  привет\n\nкак дела  ')).toBe('привет как дела')
  })

  it('режет до предела с многоточием, не разрывая эмодзи', () => {
    const long = '😀'.repeat(150)
    const result = truncate(long)
    expect(Array.from(result)).toHaveLength(NOTIFICATION_BODY_MAX)
    expect(result.endsWith('😀…')).toBe(true)
  })
})

describe('notificationContent', () => {
  it('личный чат: заголовок — собеседник, тело — текст', () => {
    expect(
      notificationContent({
        chatType: 'direct',
        chatTitle: 'Олег',
        authorName: 'Олег',
        text: 'Привет',
      }),
    ).toEqual({ title: 'Олег', body: 'Привет' })
  })

  it('группа: тело «Имя: текст»', () => {
    expect(
      notificationContent({ chatType: 'group', chatTitle: 'Клуб', authorName: 'Анна', text: 'Ок' }),
    ).toEqual({ title: 'Клуб', body: 'Анна: Ок' })
  })

  it('тег по чату', () => {
    expect(notificationTag(21)).toBe('chat-21')
  })
})

describe('shouldNotify', () => {
  const base = { authorId: 2, meId: 1, kind: 'text' as const, pageInactive: true, allowed: true }

  it('чужое текстовое в неактивной вкладке — да', () => {
    expect(shouldNotify(base)).toBe(true)
  })

  it('своё, системное, активная вкладка, нет разрешения, нет сессии — нет', () => {
    expect(shouldNotify({ ...base, authorId: 1 })).toBe(false)
    expect(shouldNotify({ ...base, kind: 'system' })).toBe(false)
    expect(shouldNotify({ ...base, pageInactive: false })).toBe(false)
    expect(shouldNotify({ ...base, allowed: false })).toBe(false)
    expect(shouldNotify({ ...base, meId: null })).toBe(false)
  })
})
