import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import { Button } from '../Button'
import { Icon } from '../Icon'
import { IconButton } from '../IconButton'
import { getToasts, subscribeToasts, toast, type ToastItem } from './toastStore'
import styles from './Toast.module.css'

const supportsPopover = typeof HTMLElement !== 'undefined' && 'showPopover' in HTMLElement.prototype

/**
 * Место показа тостов: десктоп — снизу слева, мобильный — сверху. Ставится один раз
 * в корне приложения. Ошибки озвучиваются сразу (assertive), остальное — вежливо.
 */
export function ToastViewport() {
  const items = useSyncExternalStore(subscribeToasts, getToasts)
  const ref = useRef<HTMLDivElement>(null)

  // Через Popover API поднимаем область в верхний слой, чтобы тосты были видны и
  // поверх открытого модального окна; при каждом новом тосте — снова наверх.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el || !supportsPopover) return
    if (el.matches(':popover-open')) el.hidePopover()
    if (items.length > 0) el.showPopover()
  }, [items])

  const polite = items.filter((item) => item.tone !== 'error')
  const assertive = items.filter((item) => item.tone === 'error')

  return (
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
    </div>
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
