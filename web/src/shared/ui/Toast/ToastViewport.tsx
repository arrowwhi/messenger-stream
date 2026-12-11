import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import { createPortal } from 'react-dom'
import { Button } from '../Button'
import { Icon } from '../Icon'
import { IconButton } from '../IconButton'
import { subscribeModals, topModal } from '../Modal/modalStack'
import { getToasts, subscribeToasts, toast, type ToastItem } from './toastStore'
import styles from './Toast.module.css'

const supportsPopover = typeof HTMLElement !== 'undefined' && 'showPopover' in HTMLElement.prototype

/** Узел, в который рендерятся тосты. Сам узел переносится между body и модальными окнами. */
let host: HTMLDivElement | null = null
function getHost(): HTMLDivElement {
  if (!host) {
    host = document.createElement('div')
    host.dataset.toastHost = ''
  }
  return host
}

/**
 * Место показа тостов: десктоп — снизу слева, мобильный — сверху. Ставится один раз
 * в корне приложения. Ошибки озвучиваются сразу (assertive), остальное — вежливо.
 *
 * Модальное окно (showModal) делает инертным всё вне себя: тост был бы виден, но
 * не нажимался и не зачитывался. Поэтому узел с тостами живёт внутри верхнего
 * открытого <dialog>, а когда окон нет — в body. Узел переносится целиком, без
 * перемонтирования: таймеры и live-регионы сохраняются.
 */
export function ToastViewport() {
  const items = useSyncExternalStore(subscribeToasts, getToasts)
  const ref = useRef<HTMLDivElement>(null)
  const target = getHost()

  // Через Popover API область поднимается в верхний слой: поверх окна и его overflow.
  // После переноса узла и при каждом новом тосте — снова наверх.
  const raise = () => {
    const el = ref.current
    if (!el || !supportsPopover || !el.isConnected) return
    if (el.matches(':popover-open')) el.hidePopover()
    if (getToasts().length > 0) el.showPopover()
  }
  const raiseRef = useRef(raise)
  useLayoutEffect(() => {
    raiseRef.current = raise
  })

  useLayoutEffect(() => {
    const place = () => {
      const parent = topModal() ?? document.body
      if (target.parentNode !== parent) parent.appendChild(target)
      raiseRef.current()
    }
    place()
    const unsubscribe = subscribeModals(place)
    return () => {
      unsubscribe()
      target.remove()
    }
  }, [target])

  useLayoutEffect(() => {
    raiseRef.current()
  }, [items])

  const polite = items.filter((item) => item.tone !== 'error')
  const assertive = items.filter((item) => item.tone === 'error')

  return createPortal(
    <div
      ref={ref}
      className={styles.viewport}
      popover={supportsPopover ? 'manual' : undefined}
      data-fallback={supportsPopover ? undefined : true}
    >
      <div className={styles.region} aria-live="polite">
        {polite.map((item) => (
          <ToastView key={item.id} item={item} />
        ))}
      </div>
      <div className={styles.region} aria-live="assertive">
        {assertive.map((item) => (
          <ToastView key={item.id} item={item} />
        ))}
      </div>
    </div>,
    target,
  )
}

const TONE_ICON = { success: 'check', error: 'warning' } as const

function ToastView({ item }: { item: ToastItem }) {
  const [paused, setPaused] = useState(false)
  const remaining = useRef(item.duration)

  // Автозакрытие; при наведении и фокусе таймер на паузе и потом досчитывает остаток
  useEffect(() => {
    if (paused) return
    const started = Date.now()
    const timer = window.setTimeout(() => toast.dismiss(item.id), remaining.current)
    return () => {
      window.clearTimeout(timer)
      remaining.current -= Date.now() - started
    }
  }, [paused, item.id])

  return (
    <div
      className={styles.toast}
      data-tone={item.tone}
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
    >
      {item.tone !== 'neutral' && (
        <Icon name={TONE_ICON[item.tone]} size={20} className={styles.icon} />
      )}
      <p className={styles.text}>{item.text}</p>
      {item.action && (
        <Button
          variant="text"
          size="s"
          onClick={() => {
            item.action?.onClick()
            toast.dismiss(item.id)
          }}
        >
          {item.action.label}
        </Button>
      )}
      <IconButton icon="close" label="Закрыть" size={32} onClick={() => toast.dismiss(item.id)} />
    </div>
  )
}
