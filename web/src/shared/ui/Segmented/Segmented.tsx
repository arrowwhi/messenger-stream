import { useRef, type KeyboardEvent } from 'react'
import { cx } from '@/shared/lib/cx'
import { Icon, type IconName } from '../Icon'
import type { PreviewState } from '../types'
import styles from './Segmented.module.css'

export interface SegmentedOption<T extends string> {
  value: T
  label: string
  icon?: IconName
}

export interface SegmentedProps<T extends string> {
  options: SegmentedOption<T>[]
  value: T
  onChange: (value: T) => void
  ariaLabel: string
  fullWidth?: boolean
  size?: 's' | 'm'
  className?: string
  /** Для витрины: показать состояние у невыбранного сегмента. */
  'data-preview'?: PreviewState
}

/** Сегменты: выбор одного из 2–3 вариантов (radiogroup, стрелки, Home/End). */
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  ariaLabel,
  fullWidth = false,
  size = 'm',
  className,
  'data-preview': preview,
}: SegmentedProps<T>) {
  const refs = useRef<Array<HTMLButtonElement | null>>([])
  const selectedIndex = Math.max(
    0,
    options.findIndex((option) => option.value === value),
  )

  const select = (index: number) => {
    const option = options[index]
    if (!option) return
    onChange(option.value)
    refs.current[index]?.focus()
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const last = options.length - 1
    let next: number | null = null
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown')
      next = selectedIndex === last ? 0 : selectedIndex + 1
    if (event.key === 'ArrowLeft' || event.key === 'ArrowUp')
      next = selectedIndex === 0 ? last : selectedIndex - 1
    if (event.key === 'Home') next = 0
    if (event.key === 'End') next = last
    if (next === null) return
    event.preventDefault()
    select(next)
  }

  // Состояние для витрины показываем на первом невыбранном сегменте
  const previewIndex = preview ? options.findIndex((_, index) => index !== selectedIndex) : -1

  return (
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      className={cx(styles.root, className)}
      data-full-width={fullWidth || undefined}
      data-size={size}
      onKeyDown={handleKeyDown}
    >
      {options.map((option, index) => {
        const selected = index === selectedIndex
        return (
          <button
            key={option.value}
            ref={(node) => {
              refs.current[index] = node
            }}
            type="button"
            role="radio"
            aria-checked={selected}
            tabIndex={selected ? 0 : -1}
            className={styles.option}
            data-preview={index === previewIndex ? preview : undefined}
            onClick={() => onChange(option.value)}
          >
            {option.icon && <Icon name={option.icon} size={16} />}
            <span className={styles.label}>{option.label}</span>
          </button>
        )
      })}
    </div>
  )
}
