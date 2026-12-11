import { cx } from '@/shared/lib/cx'
import styles from './CountBadge.module.css'

export interface CountBadgeProps {
  count: number
  /** Озвучиваемая подпись, например «3 непрочитанных». По умолчанию — само число. */
  label?: string
  className?: string
}

/** Бейдж-счётчик непрочитанных; после 99 — «99+». Ноль не показывается. */
export function CountBadge({ count, label, className }: CountBadgeProps) {
  if (count <= 0) return null
  return (
    <span className={cx(styles.badge, className)} aria-label={label}>
      {count > 99 ? '99+' : count}
    </span>
  )
}
