import type { ReactNode } from 'react'
import { cx } from '@/shared/lib/cx'
import { Icon } from '../Icon'
import type { PreviewState } from '../types'
import styles from './SettingsRow.module.css'

export interface SettingsRowProps {
  title: string
  description?: string
  /** Элемент справа: переключатель, сегменты, кнопка. Не вместе с onClick. */
  control?: ReactNode
  /** Строка-переход: вся строка — кнопка с шевроном справа. */
  onClick?: () => void
  className?: string
  'data-preview'?: PreviewState
}

/** Строка настроек: название, описание и элемент управления справа. */
export function SettingsRow({
  title,
  description,
  control,
  onClick,
  className,
  'data-preview': preview,
}: SettingsRowProps) {
  const text = (
    <span className={styles.text}>
      <span className={styles.title}>{title}</span>
      {description && <span className={styles.description}>{description}</span>}
    </span>
  )

  if (onClick) {
    return (
      <button
        type="button"
        className={cx(styles.row, styles.link, className)}
        data-preview={preview}
        onClick={onClick}
      >
        {text}
        <Icon name="chevronRight" size={20} className={styles.chevron} />
      </button>
    )
  }

  return (
    <div className={cx(styles.row, className)}>
      {text}
      {control && <div className={styles.control}>{control}</div>}
    </div>
  )
}
