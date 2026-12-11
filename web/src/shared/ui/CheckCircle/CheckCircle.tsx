import { cx } from '@/shared/lib/cx'
import { Icon } from '../Icon'
import type { PreviewState } from '../types'
import styles from './CheckCircle.module.css'

export interface CheckCircleProps {
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  label: string
  /** Подпись не показывать (например, имя уже есть в строке списка), но озвучивать. */
  hideLabel?: boolean
  className?: string
  'data-preview'?: PreviewState
}

/** Чекбокс-кружок для выбора участников. Внутри — нативный checkbox. */
export function CheckCircle({
  checked,
  onChange,
  disabled = false,
  label,
  hideLabel = false,
  className,
  'data-preview': preview,
}: CheckCircleProps) {
  return (
    <label className={cx(styles.root, className)} data-disabled={disabled || undefined}>
      <input
        type="checkbox"
        className={styles.input}
        checked={checked}
        disabled={disabled}
        onChange={(event) => onChange(event.target.checked)}
      />
      <span className={styles.circle} data-preview={preview} aria-hidden="true">
        <Icon name="check" size={16} className={styles.check} />
      </span>
      <span className={hideLabel ? 'visually-hidden' : styles.label}>{label}</span>
    </label>
  )
}
