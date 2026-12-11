import { useEffect, useRef, type MouseEvent, type PointerEvent } from 'react'

/** Долгое нажатие, мс. */
export const LONG_PRESS_MS = 500
/** Сдвиг пальца, после которого это уже не нажатие, а прокрутка, px. */
const MOVE_TOLERANCE = 10

/**
 * Долгое нажатие пальцем (сенсорные экраны без наведения). Отменяется сдвигом пальца,
 * прокруткой (браузер шлёт `pointercancel`, когда начинает прокручивать) и отпусканием
 * раньше времени. После срабатывания гасит следующий click и системное контекстное меню.
 */
export function useLongPress(onLongPress: () => void, enabled: boolean) {
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const start = useRef<{ x: number; y: number } | null>(null)
  const fired = useRef(false)
  const callback = useRef(onLongPress)

  useEffect(() => {
    callback.current = onLongPress
  })

  const cancel = () => {
    if (timer.current !== undefined) clearTimeout(timer.current)
    timer.current = undefined
    start.current = null
  }

  useEffect(() => cancel, [])

  if (!enabled) return {}

  return {
    onPointerDown(event: PointerEvent) {
      if (event.pointerType === 'mouse' || !event.isPrimary) return
      cancel()
      fired.current = false
      start.current = { x: event.clientX, y: event.clientY }
      timer.current = setTimeout(() => {
        timer.current = undefined
        start.current = null
        fired.current = true
        callback.current()
      }, LONG_PRESS_MS)
    },
    onPointerMove(event: PointerEvent) {
      const from = start.current
      if (!from) return
      if (Math.hypot(event.clientX - from.x, event.clientY - from.y) > MOVE_TOLERANCE) cancel()
    },
    onPointerUp: cancel,
    onPointerCancel: cancel,
    onPointerLeave: cancel,
    onContextMenu(event: MouseEvent) {
      // Android показывает своё меню по долгому нажатию — у нас вместо него лист действий.
      event.preventDefault()
    },
    onClickCapture(event: MouseEvent) {
      if (!fired.current) return
      fired.current = false
      event.preventDefault()
      event.stopPropagation()
    },
  }
}
