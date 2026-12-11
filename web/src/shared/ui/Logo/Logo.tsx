import { APP_NAME } from '@/shared/config/brand'
import { cx } from '@/shared/lib/cx'
import styles from './Logo.module.css'

export interface LogoProps {
  size?: 'm' | 'l'
  className?: string
}

/** Логотип: знак (первая буква названия) и название продукта из brand.ts. */
export function Logo({ size = 'm', className }: LogoProps) {
  const letter = Array.from(APP_NAME)[0] ?? ''
  return (
    <span className={cx(styles.root, className)} data-size={size}>
      <span className={styles.mark} aria-hidden="true">
        {letter}
      </span>
      <span className={styles.name}>{APP_NAME}</span>
    </span>
  )
}
