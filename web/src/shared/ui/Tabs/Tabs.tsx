import {
  createContext,
  useContext,
  useEffect,
  useId,
  useRef,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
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
  /**
   * Префикс id вкладок и панелей. По умолчанию — свой для каждого Tabs (useId).
   * Панели внутри children получают его сами; TabPanel вне Tabs — только с тем же idPrefix.
   */
  idPrefix?: string
  /** Панели вкладок (TabPanel): получают префикс и выбранную вкладку из Tabs. */
  children?: ReactNode
  ariaLabel?: string
  className?: string
  'data-preview'?: PreviewState
}

interface TabsContextValue {
  prefix: string
  value: string
}

const TabsContext = createContext<TabsContextValue | null>(null)

const tabId = (prefix: string, id: string) => `${prefix}-tab-${id}`
const panelId = (prefix: string, id: string) => `${prefix}-panel-${id}`

/** Вкладки (tablist): стрелки, Home/End; вкладка выбирается при переходе. */
export function Tabs<T extends string = string>({
  tabs,
  value,
  onChange,
  idPrefix,
  ariaLabel,
  className,
  children,
  'data-preview': preview,
}: TabsProps<T>) {
  const autoId = useId()
  const prefix = idPrefix ?? `tabs-${autoId}`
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
    <TabsContext.Provider value={{ prefix, value }}>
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
              id={tabId(prefix, tab.id)}
              aria-selected={selected}
              aria-controls={panelId(prefix, tab.id)}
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
      {children}
    </TabsContext.Provider>
  )
}

export interface TabPanelProps {
  /** Id вкладки, которой принадлежит панель. */
  id: string
  /** Выбранная вкладка: панель видна, если value === id. Внутри Tabs берётся из него. */
  value?: string
  /** Префикс id; внутри Tabs берётся из него, вне — должен совпадать с idPrefix у Tabs. */
  idPrefix?: string
  className?: string
  children: ReactNode
}

/** Содержимое вкладки. Скрытые панели остаются в DOM с атрибутом hidden. */
export function TabPanel({ id, value, idPrefix, className, children }: TabPanelProps) {
  const context = useContext(TabsContext)
  const prefix = idPrefix ?? context?.prefix ?? 'tabs'
  const selected = value ?? context?.value
  const unlinked = !idPrefix && !context

  // Только в разработке: без Tabs вокруг и без idPrefix панель не связана со своей вкладкой
  useEffect(() => {
    if (import.meta.env.DEV && unlinked) {
      console.warn(
        `TabPanel «${id}»: связь с вкладкой потеряна — панель отрисована вне Tabs и без idPrefix. ` +
          'Положите TabPanel внутрь Tabs (children) или задайте одинаковый idPrefix у Tabs и TabPanel.',
      )
    }
  }, [unlinked, id])
  return (
    <div
      role="tabpanel"
      id={panelId(prefix, id)}
      aria-labelledby={tabId(prefix, id)}
      hidden={selected !== id}
      tabIndex={0}
      className={className}
    >
      {children}
    </div>
  )
}
