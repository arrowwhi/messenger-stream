import type { ButtonHTMLAttributes, MouseEvent, Ref } from 'react'
import { cx } from '@/shared/lib/cx'
import { Icon, type IconName } from '../Icon'
import { Spinner } from '../Spinner'
import type { PreviewState } from '../types'
import styles from './Button.module.css'

export type ButtonVariant = 'primary' | 'secondary' | 'text' | 'danger' | 'dangerText' | 'success'
export type ButtonSize = 's' | 'm' | 'l'

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
  /** Спиннер вместо текста; ширина кнопки не меняется, нажатия игнорируются. */
  loading?: boolean
  iconLeft?: IconName
  fullWidth?: boolean
  ref?: Ref<HTMLButtonElement>
  'data-preview'?: PreviewState
}

const ICON_SIZE = { s: 16, m: 20, l: 20 } as const
const SPINNER_SIZE = { s: 16, m: 20, l: 20 } as const

/** Кнопка (DESIGN.md §2.1). Варианты — data-variant, размеры — data-size. */
export function Button({
  variant = 'primary',
  size = 'm',
  loading = false,
  iconLeft,
  fullWidth = false,
  type = 'button',
  className,
  children,
  onClick,
  ref,
  ...rest
}: ButtonProps) {
  const handleClick = (event: MouseEvent<HTMLButtonElement>) => {
    if (loading) {
      event.preventDefault()
      return
    }
    onClick?.(event)
  }

  return (
    <button
      ref={ref}
      type={type}
      className={cx(styles.button, className)}
      data-variant={variant}
      data-size={size}
      data-full-width={fullWidth || undefined}
      data-loading={loading || undefined}
      aria-busy={loading || undefined}
      aria-disabled={loading || undefined}
      onClick={handleClick}
      {...rest}
    >
      <span className={styles.content}>
        {iconLeft && <Icon name={iconLeft} size={ICON_SIZE[size]} />}
        <span className={styles.label}>{children}</span>
      </span>
      {loading && (
        <span className={styles.spinner}>
          <Spinner size={SPINNER_SIZE[size]} />
        </span>
      )}
    </button>
  )
}
