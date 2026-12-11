import { useId } from 'react'
import { cx } from '@/shared/lib/cx'
import type { PreviewState } from '../types'
import styles from './Switch.module.css'

export interface SwitchProps {
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  label: string
  /** Подпись не показывать (она есть рядом, например в строке настроек), но озвучивать. */
  hideLabel?: boolean
  className?: string
  'data-preview'?: PreviewState
}

/** Переключатель вкл/выкл (role="switch"). */
export function Switch({
  checked,
  onChange,
  disabled = false,
  label,
  hideLabel = false,
  className,
  'data-preview': preview,
}: SwitchProps) {
  const labelId = useId()
  return (
    <span className={cx(styles.root, className)} data-disabled={disabled || undefined}>
      <span id={labelId} className={hideLabel ? 'visually-hidden' : styles.label}>
        {label}
      </span>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-labelledby={labelId}
        disabled={disabled}
        className={styles.track}
        data-preview={preview}
        onClick={() => onChange(!checked)}
      >
        <span className={styles.thumb} />
      </button>
    </span>
  )
}
