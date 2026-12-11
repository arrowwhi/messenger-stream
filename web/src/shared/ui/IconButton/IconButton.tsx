import type { ButtonHTMLAttributes, MouseEvent, Ref } from 'react'
import { cx } from '@/shared/lib/cx'
import { Icon, type IconName } from '../Icon'
import { Spinner } from '../Spinner'
import type { PreviewState } from '../types'
import styles from './IconButton.module.css'

export type IconButtonVariant = 'ghost' | 'secondary' | 'primary'
export type IconButtonSize = 32 | 40 | 48

export interface IconButtonProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'children'> {
  icon: IconName
  /** Обязательная подпись: становится aria-label (и всплывающей подсказкой). */
  label: string
  variant?: IconButtonVariant
  size?: IconButtonSize
  loading?: boolean
  ref?: Ref<HTMLButtonElement>
  'data-preview'?: PreviewState
}

const ICON_SIZE = { 32: 16, 40: 20, 48: 24 } as const
const SPINNER_SIZE = { 32: 16, 40: 20, 48: 20 } as const

/** Круглая кнопка с иконкой (DESIGN.md §2.1). */
export function IconButton({
  icon,
  label,
  variant = 'ghost',
  size = 40,
  loading = false,
  type = 'button',
  className,
  onClick,
  ref,
  ...rest
}: IconButtonProps) {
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
      aria-label={label}
      title={label}
      className={cx(styles.button, className)}
      data-variant={variant}
      data-size={size}
      data-loading={loading || undefined}
      aria-busy={loading || undefined}
      aria-disabled={loading || undefined}
      onClick={handleClick}
      {...rest}
    >
      {loading ? (
        <Spinner size={SPINNER_SIZE[size]} />
      ) : (
        <Icon name={icon} size={ICON_SIZE[size]} />
      )}
    </button>
  )
}
