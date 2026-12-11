import { describe, expect, it } from 'vitest'
import type { S } from '@/api'
import {
  myReaction,
  REACTION_EMOJIS,
  withFreshReactions,
  reactionChipLabel,
  toggleReaction,
  type Reaction,
} from './reactions'

const ME = 1

function r(emoji: S['Emoji'], userIds: number[], mine = false): Reaction {
  return { emoji, count: userIds.length, mine, user_ids: userIds }
}

describe('REACTION_EMOJIS', () => {
  it('шесть эмодзи контракта, у сердца селектор варианта U+FE0F', () => {
    expect(REACTION_EMOJIS).toHaveLength(6)
    expect(Array.from(REACTION_EMOJIS[1]).map((c) => c.codePointAt(0))).toEqual([0x2764, 0xfe0f])
  })
})

describe('myReaction', () => {
  it('ищет по user_ids, а не по полю mine', () => {
    expect(myReaction([r('👍', [2], true), r('🔥', [ME])], ME)).toBe('🔥')
    expect(myReaction([r('👍', [2], true)], ME)).toBeNull()
  })
})

describe('toggleReaction', () => {
  it('ставит новую реакцию в конец', () => {
    const { next, action } = toggleReaction([r('👍', [2])], '🔥', ME)
    expect(action).toBe('set')
    expect(next).toEqual([r('👍', [2]), r('🔥', [ME], true)])
  })

  it('добавляет меня к существующему виду последним', () => {
    const { next } = toggleReaction([r('👍', [2, 3])], '👍', ME)
    expect(next).toEqual([r('👍', [2, 3, ME], true)])
  })

  it('та же эмодзи снимает; опустевший вид исчезает', () => {
    expect(toggleReaction([r('👍', [ME])], '👍', ME)).toEqual({ next: [], action: 'remove' })
    expect(toggleReaction([r('👍', [2, ME])], '👍', ME).next).toEqual([r('👍', [2])])
  })

  it('другая эмодзи заменяет прежнюю', () => {
    const { next, action } = toggleReaction([r('👍', [ME, 2]), r('🔥', [3])], '🔥', ME)
    expect(action).toBe('set')
    expect(next).toEqual([r('👍', [2]), r('🔥', [3, ME], true)])
  })

  it('не меняет входной массив', () => {
    const input = [r('👍', [ME])]
    toggleReaction(input, '🔥', ME)
    expect(input).toEqual([r('👍', [ME])])
  })
})

describe('reactionChipLabel', () => {
  it('подпись для диктора', () => {
    expect(reactionChipLabel(r('👍', [2, ME]), ME)).toBe('👍 2, в том числе вы')
    expect(reactionChipLabel(r('👍', [ME]), ME)).toBe('👍 1, ваша')
    expect(reactionChipLabel(r('😂', [2, 3, 4]), ME)).toBe('😂 3')
  })
})

describe('withFreshReactions', () => {
  const thumbs = { emoji: '👍' as const, count: 1, user_ids: [2], mine: false }
  const items = [
    { id: 1, reactions: [] },
    { id: 2, reactions: [thumbs] },
  ]

  it('заменяет изменившиеся реакции и сохраняет неизменённые объекты', () => {
    const next = withFreshReactions(items, [
      { id: 1, reactions: [thumbs] },
      { id: 2, reactions: [{ ...thumbs, user_ids: [2] }] },
    ])
    expect(next).not.toBe(items)
    expect(next[0]!.reactions).toEqual([thumbs])
    expect(next[1]).toBe(items[1])
  })

  it('снимает реакцию, если на сервере её больше нет', () => {
    const next = withFreshReactions(items, [{ id: 2, reactions: [] }])
    expect(next[1]!.reactions).toEqual([])
  })

  it('без изменений возвращает тот же массив и не добавляет чужие сообщения', () => {
    expect(withFreshReactions(items, [{ id: 2, reactions: [thumbs] }])).toBe(items)
    expect(withFreshReactions(items, [{ id: 3, reactions: [thumbs] }])).toBe(items)
    expect(withFreshReactions(items, [])).toBe(items)
  })
})
