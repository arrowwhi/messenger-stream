import {
  useEffect,
  useLayoutEffect,
  useRef,
  type KeyboardEventHandler,
  type ReactNode,
  type Ref,
  type RefObject,
} from 'react'
import { cx } from '@/shared/lib/cx'
import styles from './Popover.module.css'

export type PopoverPlacement = 'bottom-start' | 'bottom-end' | 'top-start' | 'top-end'
export type PopoverCloseReason = 'escape' | 'outside'

export interface PopoverProps {
  /** Элемент, к которому привязан поповер. Клик по нему не считается «кликом вне». */
  anchorRef: RefObject<HTMLElement | null>
  open: boolean
  onClose: (reason: PopoverCloseReason) => void
  /** Желаемое положение; при нехватке места сверху/снизу поповер переворачивается. */
  placement?: PopoverPlacement
  children: ReactNode
  id?: string
  role?: string
  'aria-label'?: string
  'aria-labelledby'?: string
  className?: string
  onKeyDown?: KeyboardEventHandler<HTMLDivElement>
  ref?: Ref<HTMLDivElement>
}

const GAP = 4
const MARGIN = 8

// Popover API выносит элемент в верхний слой: поверх <dialog> и любых overflow.
const supportsPopover = typeof HTMLElement !== 'undefined' && 'showPopover' in HTMLElement.prototype

function position(el: HTMLElement, anchor: HTMLElement, placement: PopoverPlacement) {
  const [side, align] = placement.split('-') as ['bottom' | 'top', 'start' | 'end']
  const a = anchor.getBoundingClientRect()
  const width = el.offsetWidth
  const height = el.offsetHeight
  const viewportWidth = document.documentElement.clientWidth
  const viewportHeight = window.innerHeight

  const below = viewportHeight - a.bottom - GAP - MARGIN
  const above = a.top - GAP - MARGIN
  let finalSide = side
  if (side === 'bottom' && height > below && above > below) finalSide = 'top'
  if (side === 'top' && height > above && below > above) finalSide = 'bottom'

  let top = finalSide === 'bottom' ? a.bottom + GAP : a.top - GAP - height
  let left = align === 'end' ? a.right - width : a.left
  left = Math.min(Math.max(left, MARGIN), viewportWidth - width - MARGIN)
  top = Math.min(Math.max(top, MARGIN), viewportHeight - height - MARGIN)

  el.style.top = `${Math.round(top)}px`
  el.style.left = `${Math.round(Math.max(left, MARGIN))}px`
  el.dataset.side = finalSide
}

/**
 * Поповер у якоря: своё позиционирование (под/над, переворот), закрытие по Esc и
 * клику вне. Рендерится на месте, без портала: внутри модального окна он остаётся
 * его потомком и не становится инертным.
 */
export function Popover({
  anchorRef,
  open,
  onClose,
  placement = 'bottom-start',
  children,
  className,
  ref,
  ...rest
}: PopoverProps) {
  const popoverRef = useRef<HTMLDivElement | null>(null)
  const onCloseRef = useRef(onClose)
  useLayoutEffect(() => {
    onCloseRef.current = onClose
  })

  useLayoutEffect(() => {
    const el = popoverRef.current
    const anchor = anchorRef.current
    if (!open || !el || !anchor) return
    if (supportsPopover && !el.matches(':popover-open')) el.showPopover()
    const update = () => position(el, anchor, placement)
    update()
    const observer = new ResizeObserver(update)
    observer.observe(el)
    window.addEventListener('resize', update)
    window.addEventListener('scroll', update, true)
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', update)
      window.removeEventListener('scroll', update, true)
      if (supportsPopover && el.matches(':popover-open')) el.hidePopover()
    }
  }, [open, placement, anchorRef])

  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node
      if (popoverRef.current?.contains(target) || anchorRef.current?.contains(target)) return
      onCloseRef.current('outside')
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      // Не даём Esc закрыть заодно модальное окно, внутри которого открыт поповер
      event.preventDefault()
      event.stopPropagation()
      onCloseRef.current('escape')
    }
    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('keydown', onKeyDown, true)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('keydown', onKeyDown, true)
    }
  }, [open, anchorRef])

  if (!open) return null

  return (
    <div
      ref={(node) => {
        popoverRef.current = node
        if (typeof ref === 'function') ref(node)
        else if (ref) ref.current = node
      }}
      popover={supportsPopover ? 'manual' : undefined}
      className={cx(styles.popover, className)}
      {...rest}
    >
      {children}
    </div>
  )
}
