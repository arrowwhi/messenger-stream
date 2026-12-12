import { describe, expect, it } from 'vitest'
import type { S } from '@/api'
import { chatRemovedText } from './removedText'

const group = (ownerId: number, memberCount: number) =>
  ({ id: 7, type: 'group', owner_id: ownerId, member_count: memberCount }) as S['Chat']
const members = (n: number) =>
  Array.from({ length: n }, (_, i) => ({ user: { id: i + 1 } })) as S['Member'][]

describe('chatRemovedText', () => {
  it('владелец и единственный участник — «Группа удалена»', () => {
    expect(chatRemovedText(group(1, 1), undefined, 1)).toBe('Группа удалена')
    expect(chatRemovedText(group(1, 3), members(1), 1)).toBe('Группа удалена')
  })

  it('владелец при других участниках — прежний текст', () => {
    expect(chatRemovedText(group(1, 2), undefined, 1)).toBe('Вас удалили из группы')
    expect(chatRemovedText(group(1, 1), members(2), 1)).toBe('Вас удалили из группы')
  })

  it('не владелец или данных нет — прежний текст', () => {
    expect(chatRemovedText(group(2, 1), undefined, 1)).toBe('Вас удалили из группы')
    expect(chatRemovedText(undefined, undefined, 1)).toBe('Вас удалили из группы')
    expect(chatRemovedText(group(1, 1), undefined, undefined)).toBe('Вас удалили из группы')
  })
})
