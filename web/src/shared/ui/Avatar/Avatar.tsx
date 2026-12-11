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
  /**
   * Точка «в сети» справа снизу (success/solid, 25 % диаметра, не меньше 8 px) с
   * прозрачным зазором 2 px — сквозь него виден фон под аватаром.
   */
  online?: boolean
  className?: string
}

/** Аватар: инициалы на цветном круге (DESIGN.md §0, §2.1). */
export function Avatar({
  name,
  colorKey,
  size = 40,
  speaking = false,
  labelled = false,
  online = false,
  className,
}: AvatarProps) {
  const color = avatarColor(colorKey)
  const label = online ? `${name}, ${ONLINE_LABEL}` : name
  const avatar = (
    <span
      className={cx(styles.avatar, !online && className)}
      data-size={size}
      data-speaking={speaking || undefined}
      data-online={online || undefined}
      style={{ backgroundColor: `var(--avatar-${color})` }}
      {...(labelled && !online ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
    >
      {initials(name, size <= 24 ? 1 : 2)}
    </span>
  )
  if (!online) return avatar
  return (
    <span
      className={cx(styles.presence, className)}
      data-size={size}
      {...(labelled ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
    >
      {avatar}
      <span className={styles.dot} />
    </span>
  )
}

const ONLINE_LABEL = 'в сети'
