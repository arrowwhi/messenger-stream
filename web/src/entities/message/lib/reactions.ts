// Реакции сообщения: фиксированный набор и чистые преобразования списка реакций.
//
// Поле `Reaction.mine` не используется: «моя» считается по `user_ids.includes(meId)`.
// Так событие, пришедшее раньше `ready` или из другой вкладки, не путает отметку.

import type { S } from '@/api'

export type Emoji = S['Emoji']
export type Reaction = S['Reaction']

/**
 * Набор реакций по контракту, в порядке показа. Значения проверяет типом `Emoji`
 * (у «❤️» обязателен селектор варианта U+FE0F) — опечатка ломает typecheck.
 */
export const REACTION_EMOJIS = [
  '👍',
  '❤️',
  '😂',
  '😮',
  '😢',
  '🔥',
] as const satisfies readonly Emoji[]

/** Есть ли я среди поставивших эту реакцию. */
export function isMine(reaction: Reaction, meId: number): boolean {
  return reaction.user_ids.includes(meId)
}

/** Моя реакция на сообщение (у пользователя не больше одной); null — нет. */
export function myReaction(reactions: readonly Reaction[], meId: number): Emoji | null {
  return reactions.find((r) => isMine(r, meId))?.emoji ?? null
}

/** Убрать меня из реакций; опустевшие виды исчезают. */
function withoutMe(reactions: readonly Reaction[], meId: number): Reaction[] {
  const result: Reaction[] = []
  for (const r of reactions) {
    if (!isMine(r, meId)) {
      result.push(r)
      continue
    }
    const userIds = r.user_ids.filter((id) => id !== meId)
    if (userIds.length > 0)
      result.push({ ...r, user_ids: userIds, count: userIds.length, mine: false })
  }
  return result
}

export interface ReactionToggle {
  /** Реакции после действия — для оптимистичного показа. */
  next: Reaction[]
  /** `set` — поставить или заменить `emoji`, `remove` — снять свою. */
  action: 'set' | 'remove'
}

/**
 * Нажатие на эмодзи: та же, что уже стоит, — снять; другая — заменить (прежняя снимается).
 * Новая реакция встаёт в конец списка видов, я — в конец поставивших (порядок постановки).
 */
export function toggleReaction(
  reactions: readonly Reaction[],
  emoji: Emoji,
  meId: number,
): ReactionToggle {
  const current = myReaction(reactions, meId)
  const rest = withoutMe(reactions, meId)
  if (current === emoji) return { next: rest, action: 'remove' }
  const index = rest.findIndex((r) => r.emoji === emoji)
  if (index < 0) {
    return { next: [...rest, { emoji, count: 1, mine: true, user_ids: [meId] }], action: 'set' }
  }
  const target = rest[index]!
  const userIds = [...target.user_ids, meId]
  const next = rest.slice()
  next[index] = { ...target, user_ids: userIds, count: userIds.length, mine: true }
  return { next, action: 'set' }
}

/**
 * Реакции, в которых моя — `emoji` (null — моей нет), остальные как в `reactions`.
 * Так показывается желаемое состояние поверх серверного, пока запрос идёт.
 */
export function withMyReaction(
  reactions: readonly Reaction[],
  emoji: Emoji | null,
  meId: number,
): Reaction[] {
  if (myReaction(reactions, meId) === emoji) return reactions.slice()
  if (emoji === null) return withoutMe(reactions, meId)
  return toggleReaction(reactions, emoji, meId).next
}

/** Подпись чипа для экранного диктора: «👍 2, в том числе вы». */
export function reactionChipLabel(reaction: Reaction, meId: number): string {
  const base = `${reaction.emoji} ${reaction.count}`
  if (!isMine(reaction, meId)) return base
  return reaction.count === 1 ? `${base}, ваша` : `${base}, в том числе вы`
}

function sameReactions(a: readonly Reaction[], b: readonly Reaction[]): boolean {
  if (a.length !== b.length) return false
  return a.every((r, i) => {
    const o = b[i]!
    return (
      r.emoji === o.emoji &&
      r.count === o.count &&
      r.user_ids.length === o.user_ids.length &&
      r.user_ids.every((id, j) => id === o.user_ids[j])
    )
  })
}

/**
 * Подставить свежие реакции из `fresh` уже загруженным сообщениям окна (перечитывание
 * после обрыва). Сообщения, которых нет в `items`, не добавляются. Если ничего не
 * изменилось — возвращает тот же массив (без лишней перерисовки), у неизменённых
 * сообщений сохраняется прежний объект.
 */
export function withFreshReactions<T extends { id: number; reactions: Reaction[] }>(
  items: readonly T[],
  fresh: readonly { id: number; reactions: Reaction[] }[],
): readonly T[] {
  if (fresh.length === 0) return items
  const byId = new Map(fresh.map((m) => [m.id, m.reactions]))
  let changed = false
  const next = items.map((m) => {
    const reactions = byId.get(m.id)
    if (!reactions || sameReactions(m.reactions, reactions)) return m
    changed = true
    return { ...m, reactions }
  })
  return changed ? next : items
}
