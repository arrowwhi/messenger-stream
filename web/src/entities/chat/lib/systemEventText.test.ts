import { describe, expect, it } from 'vitest'
import type { S } from '@/api'
import {
  formatCallDuration,
  isMissedCallFor,
  systemEventText,
  systemEventUserIds,
  type SystemTextContext,
} from './systemEventText'

const ME = 1
const ANNA = 2
const IVAN = 3
const OLEG = 4
const MASHA = 5
const GHOST = 99

const NAMES: Record<number, string> = {
  [ME]: 'Борис',
  [ANNA]: 'Анна',
  [IVAN]: 'Иван',
  [OLEG]: 'Олег',
  [MASHA]: 'Маша',
}

type Event = S['SystemEvent']

function msg(authorId: number, system: Event | null) {
  return { author_id: authorId, system }
}

function ctx(over: Partial<SystemTextContext> = {}): SystemTextContext {
  return { meId: ME, chatType: 'group', nameOf: (id) => NAMES[id], ...over }
}

const text = (authorId: number, system: Event, over?: Partial<SystemTextContext>) =>
  systemEventText(msg(authorId, system), ctx(over))

describe('systemEventText: группа', () => {
  it('group_created', () => {
    expect(text(ANNA, { event: 'group_created' })).toBe('Создатель группы — Анна')
    expect(text(ME, { event: 'group_created' })).toBe('Вы создали группу')
  })

  it('members_added: автор другой', () => {
    expect(text(ANNA, { event: 'members_added', user_ids: [IVAN] })).toBe('Иван теперь в группе')
    expect(text(ANNA, { event: 'members_added', user_ids: [IVAN, OLEG] })).toBe(
      'Иван и Олег теперь в группе',
    )
    expect(text(ANNA, { event: 'members_added', user_ids: [IVAN, OLEG, MASHA] })).toBe(
      'Иван, Олег и Маша теперь в группе',
    )
  })

  it('members_added: добавили меня', () => {
    expect(text(ANNA, { event: 'members_added', user_ids: [ME] })).toBe('Вы теперь в группе')
    expect(text(ANNA, { event: 'members_added', user_ids: [IVAN, ME] })).toBe(
      'Вы и Иван теперь в группе',
    )
    expect(text(ANNA, { event: 'members_added', user_ids: [OLEG, ME, IVAN] })).toBe(
      'Вы, Олег и Иван теперь в группе',
    )
  })

  it('members_added: автор я', () => {
    expect(text(ME, { event: 'members_added', user_ids: [IVAN, OLEG] })).toBe(
      'Вы добавили в группу: Иван и Олег',
    )
  })

  it('member_removed', () => {
    expect(text(ANNA, { event: 'member_removed', user_id: IVAN })).toBe('Из группы удалили: Иван')
    expect(text(ANNA, { event: 'member_removed', user_id: ME })).toBe('Вас удалили из группы')
    expect(text(ME, { event: 'member_removed', user_id: IVAN })).toBe('Вы удалили из группы: Иван')
  })

  it('member_left', () => {
    expect(text(IVAN, { event: 'member_left' })).toBe('Иван больше не в группе')
    expect(text(ME, { event: 'member_left' })).toBe('Вы вышли из группы')
  })

  it('group_renamed', () => {
    expect(text(ANNA, { event: 'group_renamed', title: 'Дача' })).toBe(
      'Новое название группы — «Дача»',
    )
    expect(text(ME, { event: 'group_renamed', title: 'Дача' })).toBe(
      'Вы переименовали группу в «Дача»',
    )
  })

  it('owner_changed', () => {
    expect(text(ANNA, { event: 'owner_changed', user_id: IVAN })).toBe(
      'Новый владелец группы — Иван',
    )
    expect(text(ANNA, { event: 'owner_changed', user_id: ME })).toBe('Вы теперь владелец группы')
    expect(text(ME, { event: 'owner_changed', user_id: IVAN })).toBe(
      'Вы передали группу. Новый владелец — Иван',
    )
  })
})

describe('systemEventText: звонки', () => {
  it('call_ended', () => {
    expect(text(ANNA, { event: 'call_ended', duration_sec: 720 }, { chatType: 'direct' })).toBe(
      'Звонок · 12 мин',
    )
    expect(text(ANNA, { event: 'call_ended', duration_sec: 34 * 60 })).toBe(
      'Звонок завершён · 34 мин',
    )
  })

  it('call_missed', () => {
    const missed = (reason: S['SystemCallMissed']['reason']): Event => ({
      event: 'call_missed',
      reason,
    })
    expect(text(ANNA, missed('no_answer'), { chatType: 'direct' })).toBe('Пропущенный звонок')
    expect(text(ME, missed('no_answer'))).toBe('Исходящий звонок · нет ответа')
    expect(text(ME, missed('declined'))).toBe('Исходящий звонок · отклонён')
    expect(text(ME, missed('cancelled'))).toBe('Исходящий звонок · отменён')
    expect(text(ME, missed('busy'))).toBe('Исходящий звонок · занято')
  })
})

describe('systemEventText: крайние случаи', () => {
  it('не системное сообщение — пустая строка', () => {
    expect(systemEventText(msg(ANNA, null), ctx())).toBe('')
  })

  it('имя не загрузилось — «Участник»', () => {
    expect(text(GHOST, { event: 'group_created' })).toBe('Создатель группы — Участник')
    expect(text(ANNA, { event: 'members_added', user_ids: [GHOST, IVAN] })).toBe(
      'Участник и Иван теперь в группе',
    )
    expect(text(GHOST, { event: 'member_left' })).toBe('Участник больше не в группе')
    expect(text(ANNA, { event: 'owner_changed', user_id: GHOST })).toBe(
      'Новый владелец группы — Участник',
    )
  })

  it('meId: null — «Вы» не подставляется', () => {
    const anon = { meId: null }
    expect(text(ME, { event: 'group_created' }, anon)).toBe('Создатель группы — Борис')
    expect(text(ANNA, { event: 'members_added', user_ids: [ME] }, anon)).toBe(
      'Борис теперь в группе',
    )
    expect(text(ANNA, { event: 'member_removed', user_id: ME }, anon)).toBe(
      'Из группы удалили: Борис',
    )
    expect(text(ME, { event: 'member_left' }, anon)).toBe('Борис больше не в группе')
    expect(text(ANNA, { event: 'owner_changed', user_id: ME }, anon)).toBe(
      'Новый владелец группы — Борис',
    )
    expect(text(ME, { event: 'call_missed', reason: 'busy' }, anon)).toBe('Пропущенный звонок')
  })
})

describe('formatCallDuration', () => {
  it('секунды, минуты, часы', () => {
    expect(formatCallDuration(0)).toBe('0 с')
    expect(formatCallDuration(-5)).toBe('0 с')
    expect(formatCallDuration(45)).toBe('45 с')
    expect(formatCallDuration(59.6)).toBe('1 мин')
    expect(formatCallDuration(720)).toBe('12 мин')
    expect(formatCallDuration(3600)).toBe('1 ч')
    expect(formatCallDuration(3900)).toBe('1 ч 5 мин')
  })
})

describe('isMissedCallFor', () => {
  const missed = msg(ANNA, { event: 'call_missed', reason: 'no_answer' })

  it('чужой пропущенный — да, свой исходящий — нет', () => {
    expect(isMissedCallFor(missed, ME)).toBe(true)
    expect(isMissedCallFor(missed, ANNA)).toBe(false)
  })

  it('не call_missed — нет', () => {
    expect(isMissedCallFor(msg(ANNA, { event: 'call_ended', duration_sec: 10 }), ME)).toBe(false)
    expect(isMissedCallFor(msg(ANNA, null), ME)).toBe(false)
  })
})

describe('systemEventUserIds', () => {
  it('нужные id по событию', () => {
    expect(systemEventUserIds(msg(ANNA, null))).toEqual([])
    expect(systemEventUserIds(msg(ANNA, { event: 'group_created' }))).toEqual([ANNA])
    expect(
      systemEventUserIds(msg(ANNA, { event: 'members_added', user_ids: [IVAN, OLEG] })),
    ).toEqual([ANNA, IVAN, OLEG])
    expect(systemEventUserIds(msg(ANNA, { event: 'member_removed', user_id: IVAN }))).toEqual([
      ANNA,
      IVAN,
    ])
    expect(systemEventUserIds(msg(IVAN, { event: 'member_left' }))).toEqual([IVAN])
    expect(systemEventUserIds(msg(ANNA, { event: 'group_renamed', title: 'Дача' }))).toEqual([ANNA])
    expect(systemEventUserIds(msg(ANNA, { event: 'owner_changed', user_id: IVAN }))).toEqual([
      ANNA,
      IVAN,
    ])
    expect(systemEventUserIds(msg(ANNA, { event: 'call_ended', duration_sec: 10 }))).toEqual([])
    expect(systemEventUserIds(msg(ANNA, { event: 'call_missed', reason: 'no_answer' }))).toEqual([])
  })
})
