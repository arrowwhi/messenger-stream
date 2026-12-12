import { afterEach, describe, expect, it, vi } from 'vitest'
import type { S } from '@/api'
import { chatAriaLabel, chatPreview } from './preview'

// Флаг звонков задаётся при сборке; в тесте переключаем его через изменяемую обёртку.
const flags = vi.hoisted(() => ({ calls: false }))
vi.mock('@/shared/config/features', () => ({
  get CALLS_ENABLED() {
    return flags.calls
  },
}))

const ME = 1
const PEER = 2

function message(over: Partial<S['Message']>): S['Message'] {
  return {
    id: 10,
    chat_id: 5,
    author_id: PEER,
    kind: 'text',
    text: 'Привет',
    reply_to: null,
    system: null,
    reactions: [],
    client_id: null,
    created_at: '2026-12-11T10:00:00Z',
    ...over,
  }
}

function chat(over: Partial<S['Chat']>): S['Chat'] {
  return {
    id: 5,
    type: 'direct',
    title: null,
    peer: null,
    owner_id: ME,
    member_count: 2,
    last_message: message({}),
    unread_count: 0,
    my_last_read_message_id: 0,
    others_last_read_message_id: 0,
    call: null,
    created_at: '2026-12-11T09:00:00Z',
    ...over,
  }
}

const activeCall = { call_id: 'c1', chat_id: 5, count: 1 } as unknown as S['CallSummary']

const missed = message({
  kind: 'system',
  text: null,
  system: { event: 'call_missed', reason: 'no_answer' },
})

const ctx = { meId: ME, typingUserIds: [], nameOf: () => 'Борис' }

describe('chatPreview: строки звонков и флаг CALLS_ENABLED', () => {
  afterEach(() => {
    flags.calls = false
  })

  it('звонки включены: идущий звонок — «Идёт звонок»', () => {
    flags.calls = true
    expect(chatPreview(chat({ call: activeCall }), ctx)).toEqual({
      kind: 'call',
      text: 'Идёт звонок',
    })
  })

  it('звонки включены: чужой пропущенный — «Пропущенный звонок»', () => {
    flags.calls = true
    expect(chatPreview(chat({ last_message: missed }), ctx)).toEqual({
      kind: 'missed',
      text: 'Пропущенный звонок',
    })
  })

  it('звонки выключены: идущий звонок не виден, превью — последнее сообщение', () => {
    expect(chatPreview(chat({ call: activeCall }), ctx)).toEqual({ kind: 'text', text: 'Привет' })
  })

  it('звонки выключены: пропущенный звонок — обычная системная строка, не kind missed', () => {
    const preview = chatPreview(chat({ last_message: missed }), ctx)
    expect(preview.kind).toBe('system')
  })
})

describe('chatAriaLabel: статус собеседника', () => {
  const direct = chat({ peer: { id: PEER, login: 'anna', name: 'Анна Смирнова' } })
  const text = { kind: 'text', text: 'Привет' } as const

  it('в сети', () => {
    expect(chatAriaLabel(direct, text, null, '14:32', 'в сети')).toBe(
      'Анна Смирнова, в сети, Привет, 14:32',
    )
  })

  it('полная фраза «был(а) в сети …»', () => {
    expect(chatAriaLabel(direct, text, null, '14:32', 'был(а) в сети 5 минут назад')).toBe(
      'Анна Смирнова, был(а) в сети 5 минут назад, Привет, 14:32',
    )
  })

  it('статус неизвестен — без него', () => {
    expect(chatAriaLabel(direct, text, null, '14:32')).toBe('Анна Смирнова, Привет, 14:32')
    expect(chatAriaLabel(direct, text, null, '14:32', '')).toBe('Анна Смирнова, Привет, 14:32')
  })
})
