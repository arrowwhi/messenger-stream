import {
  useEffect,
  useId,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
} from 'react'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { cx } from '@/shared/lib/cx'
import { Icon, type IconName } from '../Icon'
import { useModalDialog } from '../Modal/useModalDialog'
import { Popover, type PopoverCloseReason } from '../Popover'
import type { PreviewState } from '../types'
import styles from './Menu.module.css'

export interface MenuItem {
  id: string
  label: string
  icon?: IconName
  /** Разрушительный пункт — красным. */
  danger?: boolean
  disabled?: boolean
  onSelect: () => void
}

/** Свойства, которые Menu передаёт своей кнопке-триггеру. */
export interface MenuTriggerProps {
  ref: RefObject<HTMLButtonElement | null>
  onClick: () => void
  'aria-haspopup': 'menu'
  'aria-expanded': boolean
  'aria-controls': string | undefined
}

export interface MenuProps {
  /** Кнопка, открывающая меню: получает ref, onClick и aria-атрибуты. */
  trigger: (props: MenuTriggerProps) => ReactNode
  items: MenuItem[]
  /** Край триггера, к которому выравнивается меню. */
  align?: 'start' | 'end'
  /** Подпись меню для экранного диктора; на мобильном — заголовок нижнего листа. */
  label?: string
}

/**
 * Меню действий (role="menu"): стрелки, Home/End, Esc и клик вне закрывают, фокус
 * возвращается на триггер. На экране < 768 px — нижний лист.
 */
export function Menu({ trigger, items, align = 'start', label = 'Действия' }: MenuProps) {
  const [open, setOpen] = useState(false)
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const menuId = useId()
  const isMobile = useIsMobile()

  const close = (returnFocus: boolean) => {
    setOpen(false)
    if (returnFocus) triggerRef.current?.focus()
  }

  const select = (item: MenuItem) => {
    if (item.disabled) return
    close(true)
    item.onSelect()
  }

  const list = (
    <MenuList
      id={menuId}
      label={label}
      items={items}
      onSelect={select}
      onTab={() => close(false)}
    />
  )

  return (
    <>
      {trigger({
        ref: triggerRef,
        onClick: () => setOpen((value) => !value),
        'aria-haspopup': 'menu',
        'aria-expanded': open,
        'aria-controls': open ? menuId : undefined,
      })}
      {isMobile ? (
        <MenuSheet open={open} label={label} onClose={() => setOpen(false)}>
          {list}
        </MenuSheet>
      ) : (
        <Popover
          anchorRef={triggerRef}
          open={open}
          onClose={(reason: PopoverCloseReason) => close(reason === 'escape')}
          placement={align === 'end' ? 'bottom-end' : 'bottom-start'}
        >
          {list}
        </Popover>
      )}
    </>
  )
}

const enabledItems = (root: HTMLElement | null) =>
  Array.from(root?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)') ?? [])

interface MenuListProps {
  id: string
  label: string
  items: MenuItem[]
  onSelect: (item: MenuItem) => void
  onTab: () => void
}

function MenuList({ id, label, items, onSelect, onTab }: MenuListProps) {
  const ref = useRef<HTMLDivElement>(null)

  // При открытии фокус — на первый доступный пункт
  useEffect(() => {
    enabledItems(ref.current)[0]?.focus()
  }, [])

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const buttons = enabledItems(ref.current)
    const index = buttons.indexOf(document.activeElement as HTMLButtonElement)
    const last = buttons.length - 1
    let next: number | null = null
    if (event.key === 'ArrowDown') next = index >= last ? 0 : index + 1
    if (event.key === 'ArrowUp') next = index <= 0 ? last : index - 1
    if (event.key === 'Home') next = 0
    if (event.key === 'End') next = last
    if (event.key === 'Tab') {
      onTab()
      return
    }
    if (next === null) return
    event.preventDefault()
    buttons[next]?.focus()
  }

  return (
    <div
      ref={ref}
      id={id}
      role="menu"
      aria-label={label}
      className={styles.menu}
      onKeyDown={handleKeyDown}
    >
      {items.map((item) => (
        <MenuItemButton key={item.id} item={item} onSelect={onSelect} />
      ))}
    </div>
  )
}

interface MenuItemButtonProps {
  item: MenuItem
  onSelect: (item: MenuItem) => void
  'data-preview'?: PreviewState
}

function MenuItemButton({ item, onSelect, 'data-preview': preview }: MenuItemButtonProps) {
  return (
    <button
      type="button"
      role="menuitem"
      tabIndex={-1}
      disabled={item.disabled}
      className={styles.item}
      data-danger={item.danger || undefined}
      data-preview={preview}
      onClick={() => onSelect(item)}
    >
      {item.icon && <Icon name={item.icon} size={20} />}
      <span className={styles.label}>{item.label}</span>
    </button>
  )
}

interface MenuSheetProps {
  open: boolean
  label: string
  onClose: () => void
  children: ReactNode
}

/** Меню на мобильном: нижний лист с ручкой. */
function MenuSheet({ open, label, onClose, children }: MenuSheetProps) {
  const dialog = useModalDialog(open, onClose)
  return (
    <dialog {...dialog} className={styles.sheet} aria-label={label}>
      {open && (
        <>
          <span className={styles.handle} aria-hidden="true" />
          {children}
        </>
      )}
    </dialog>
  )
}

export interface MenuPreviewProps {
  items: MenuItem[]
  /** Пункт, показанный в состоянии наведения. */
  hoverId?: string
  className?: string
}

/** Статичный список пунктов меню — для витрины (без поповера и клавиатуры). */
export function MenuPreview({ items, hoverId, className }: MenuPreviewProps) {
  return (
    <div
      role="menu"
      aria-label="Пример меню"
      className={cx(styles.preview, styles.menu, className)}
    >
      {items.map((item) => (
        <MenuItemButton
          key={item.id}
          item={item}
          onSelect={() => undefined}
          data-preview={item.id === hoverId ? 'hover' : undefined}
        />
      ))}
    </div>
  )
}
