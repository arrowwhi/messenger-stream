/** Номер цвета аватара 1..8 (переменные --avatar-1…8). */
export type AvatarColor = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8

/**
 * Цвет аватара по id пользователя или группы: хеш FNV-1a от строки → 1..8.
 * Один и тот же id всегда даёт один и тот же цвет.
 */
export function avatarColor(key: string): AvatarColor {
  let hash = 0x811c9dc5
  for (let i = 0; i < key.length; i++) {
    hash ^= key.charCodeAt(i)
    hash = Math.imul(hash, 0x01000193)
  }
  return (((hash >>> 0) % 8) + 1) as AvatarColor
}
