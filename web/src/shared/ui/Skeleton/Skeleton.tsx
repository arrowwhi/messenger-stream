import type { CSSProperties } from 'react'
import { cx } from '@/shared/lib/cx'
import styles from './Skeleton.module.css'

export interface SkeletonProps {
  variant?: 'line' | 'circle' | 'chatItem' | 'bubble'
  /** Ширина строки или пузыря: число — px, строка — любое CSS-значение. */
  width?: number | string
  /** Диаметр кружка, px. */
  size?: number
  className?: string
}

/** Заглушка загружаемого содержимого. Для экранного диктора не видна. */
export function Skeleton({ variant = 'line', width, size = 40, className }: SkeletonProps) {
  if (variant === 'chatItem') {
    return (
      <div className={cx(styles.chatItem, className)} aria-hidden="true">
        <span className={cx(styles.block, styles.circle)} style={{ width: 48, height: 48 }} />
        <span className={styles.lines}>
          <span className={cx(styles.block, styles.line)} style={{ width: '55%' }} />
          <span className={cx(styles.block, styles.line)} style={{ width: '85%' }} />
        </span>
      </div>
    )
  }

  const style: CSSProperties =
    variant === 'circle' ? { width: size, height: size } : { width: width ?? '100%' }

  return (
    <span
      className={cx(styles.block, styles[variant], className)}
      style={style}
      aria-hidden="true"
    />
  )
}
