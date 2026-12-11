import { cx } from '@/shared/lib/cx'
import styles from './Spinner.module.css'

export interface SpinnerProps {
  size?: 16 | 20 | 32
  /** Подпись для экранного диктора («Загрузка…»). Без неё спиннер декоративный. */
  label?: string
  className?: string
}

/** Индикатор загрузки; цвет — currentColor. */
export function Spinner({ size = 20, label, className }: SpinnerProps) {
  return (
    <span
      className={cx(styles.root, className)}
      style={{ width: size, height: size }}
      {...(label ? { role: 'status', 'aria-label': label } : { 'aria-hidden': true })}
    >
      <svg viewBox="0 0 24 24" fill="none" className={styles.svg}>
        <circle cx="12" cy="12" r="9" stroke="currentColor" strokeWidth="2.5" opacity="0.25" />
        <path
          d="M21 12a9 9 0 0 0-9-9"
          stroke="currentColor"
          strokeWidth="2.5"
          strokeLinecap="round"
        />
      </svg>
    </span>
  )
}
