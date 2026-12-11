import { useRef, type KeyboardEvent, type ReactNode } from 'react'
import { cx } from '@/shared/lib/cx'
import { CountBadge } from '../CountBadge'
import type { PreviewState } from '../types'
import styles from './Tabs.module.css'

export interface TabItem<T extends string = string> {
  id: T
  label: string
  /** Счётчик у вкладки (например, новые сообщения в чате звонка). */
  badge?: number
}

export interface TabsProps<T extends string = string> {
  tabs: TabItem<T>[]
  value: T
  onChange: (id: T) => void
  /** Префикс id вкладок и панелей; тот же передаётся в TabPanel. */
  idPrefix?: string
  ariaLabel?: string
  className?: string
  'data-preview'?: PreviewState
}

const tabId = (prefix: string, id: string) => `${prefix}-tab-${id}`
const panelId = (prefix: string, id: string) => `${prefix}-panel-${id}`

/** Вкладки (tablist): стрелки, Home/End; вкладка выбирается при переходе. */
export function Tabs<T extends string = string>({
  tabs,
  value,
  onChange,
  idPrefix = 'tabs',
  ariaLabel,
  className,
  'data-preview': preview,
}: TabsProps<T>) {
  const refs = useRef<Array<HTMLButtonElement | null>>([])
  const selectedIndex = Math.max(
    0,
    tabs.findIndex((tab) => tab.id === value),
  )
  const previewIndex = preview ? tabs.findIndex((_, index) => index !== selectedIndex) : -1

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const last = tabs.length - 1
    let next: number | null = null
    if (event.key === 'ArrowRight') next = selectedIndex === last ? 0 : selectedIndex + 1
    if (event.key === 'ArrowLeft') next = selectedIndex === 0 ? last : selectedIndex - 1
    if (event.key === 'Home') next = 0
    if (event.key === 'End') next = last
    const tab = next === null ? undefined : tabs[next]
    if (next === null || !tab) return
    event.preventDefault()
    onChange(tab.id)
    refs.current[next]?.focus()
  }

  return (
    <div
      role="tablist"
      aria-label={ariaLabel}
      className={cx(styles.list, className)}
      onKeyDown={handleKeyDown}
    >
      {tabs.map((tab, index) => {
        const selected = index === selectedIndex
        return (
          <button
            key={tab.id}
            ref={(node) => {
              refs.current[index] = node
            }}
            type="button"
            role="tab"
            id={tabId(idPrefix, tab.id)}
            aria-selected={selected}
            aria-controls={panelId(idPrefix, tab.id)}
            tabIndex={selected ? 0 : -1}
            className={styles.tab}
            data-preview={index === previewIndex ? preview : undefined}
            onClick={() => onChange(tab.id)}
          >
            {tab.label}
            {tab.badge !== undefined && <CountBadge count={tab.badge} />}
          </button>
        )
      })}
    </div>
  )
}

export interface TabPanelProps {
  /** Id вкладки, которой принадлежит панель. */
  id: string
  /** Выбранная вкладка: панель видна, если value === id. */
  value: string
  idPrefix?: string
  className?: string
  children: ReactNode
}

/** Содержимое вкладки. Скрытые панели остаются в DOM с атрибутом hidden. */
export function TabPanel({ id, value, idPrefix = 'tabs', className, children }: TabPanelProps) {
  return (
    <div
      role="tabpanel"
      id={panelId(idPrefix, id)}
      aria-labelledby={tabId(idPrefix, id)}
      hidden={value !== id}
      tabIndex={0}
      className={className}
    >
      {children}
    </div>
  )
}
