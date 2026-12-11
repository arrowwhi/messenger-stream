import { avatarColor } from '@/shared/lib/avatarColor'
import { cx } from '@/shared/lib/cx'
import { initials } from '@/shared/lib/initials'
import styles from './Avatar.module.css'

export type AvatarSize = 24 | 32 | 40 | 48 | 72 | 96

export interface AvatarProps {
  /** Имя человека или название группы — из него берутся инициалы. */
  name: string
  /** Id пользователя или группы: по нему выбирается цвет (1–8). */
  colorKey: string
  size?: AvatarSize
  /** Кольцо «говорит» (success/text) с зазором. */
  speaking?: boolean
  /** Озвучивать имя. По умолчанию аватар декоративный: имя обычно написано рядом. */
  labelled?: boolean
  className?: string
}

/** Аватар: инициалы на цветном круге (DESIGN.md §0, §2.1). */
export function Avatar({
  name,
  colorKey,
  size = 40,
  speaking = false,
  labelled = false,
  className,
}: AvatarProps) {
  const color = avatarColor(colorKey)
  return (
    <span
      className={cx(styles.avatar, className)}
      data-size={size}
      data-speaking={speaking || undefined}
      style={{ backgroundColor: `var(--avatar-${color})` }}
      {...(labelled ? { role: 'img', 'aria-label': name } : { 'aria-hidden': true })}
    >
      {initials(name, size <= 24 ? 1 : 2)}
    </span>
  )
}
