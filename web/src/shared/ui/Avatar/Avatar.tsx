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
  /**
   * Плашка «когда был(а) в сети» справа снизу вместо точки: короткое время («5 мин»,
   * «3 ч», «2 д»). Серая, с обводкой цветом фона под аватаром; для экранного диктора
   * скрыта — статус озвучивает подпись строки. При `online` не рисуется (побеждает точка).
   * Рассчитана на аватары от 40 px.
   */
  lastSeenLabel?: string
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
  lastSeenLabel,
  className,
}: AvatarProps) {
  const badge = !online && lastSeenLabel ? lastSeenLabel : null
  const wrapped = online || badge !== null
  const color = avatarColor(colorKey)
  const label = online ? `${name}, ${ONLINE_LABEL}` : name
  const avatar = (
    <span
      className={cx(styles.avatar, !wrapped && className)}
      data-size={size}
      data-speaking={speaking || undefined}
      data-online={online || undefined}
      style={{ backgroundColor: `var(--avatar-${color})` }}
      {...(labelled && !wrapped ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
    >
      {initials(name, size <= 24 ? 1 : 2)}
    </span>
  )
  if (!wrapped) return avatar
  return (
    <span
      className={cx(styles.presence, className)}
      data-size={size}
      {...(labelled ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
    >
      {avatar}
      {online ? (
        <span className={styles.dot} />
      ) : (
        <span className={styles.lastSeen} aria-hidden="true">
          {badge}
        </span>
      )}
    </span>
  )
}

const ONLINE_LABEL = 'в сети'
