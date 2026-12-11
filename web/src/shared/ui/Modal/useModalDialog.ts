import { useEffect, useRef, type MouseEvent, type SyntheticEvent } from 'react'

/**
 * Управляет нативным <dialog> в модальном режиме (showModal): ловушка фокуса и
 * инертность остальной страницы — от браузера; Esc и клик по затемнению вызывают
 * onClose; при закрытии фокус возвращается туда, где был до открытия.
 */
export function useModalDialog(open: boolean, onClose: () => void) {
  const ref = useRef<HTMLDialogElement>(null)
  const pressedOnBackdrop = useRef(false)

  useEffect(() => {
    const dialog = ref.current
    if (!open || !dialog) return
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
    if (!dialog.open) dialog.showModal()
    return () => {
      if (dialog.open) dialog.close()
      previous?.focus({ preventScroll: true })
    }
  }, [open])

  return {
    ref,
    // Esc: закрытием управляет состояние, а не браузер
    onCancel: (event: SyntheticEvent<HTMLDialogElement>) => {
      event.preventDefault()
      onClose()
    },
    // Браузер может закрыть окно сам (повторный Esc) — синхронизируем состояние
    onClose: () => {
      if (open) onClose()
    },
    // Клик по затемнению: и нажатие, и отпускание пришлись на сам <dialog>
    onMouseDown: (event: MouseEvent<HTMLDialogElement>) => {
      pressedOnBackdrop.current = event.target === event.currentTarget
    },
    onClick: (event: MouseEvent<HTMLDialogElement>) => {
      if (pressedOnBackdrop.current && event.target === event.currentTarget) onClose()
      pressedOnBackdrop.current = false
    },
  }
}
