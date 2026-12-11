import { useEffect, useLayoutEffect, useRef, type MouseEvent, type SyntheticEvent } from 'react'
import { pushModal, removeModal } from './modalStack'

/**
 * Управляет нативным <dialog> в модальном режиме (showModal): ловушка фокуса и
 * инертность остальной страницы — от браузера; Esc и клик по затемнению вызывают
 * onClose; при закрытии фокус возвращается туда, где был до открытия.
 *
 * Открыто окно или нет, решает только проп open. Если браузер закрыл <dialog> сам
 * (в Chrome повторный Esc закрывает окно в обход отмены события cancel), а родитель
 * оставил open === true (например, ConfirmDialog во время загрузки), окно
 * открывается снова.
 */
export function useModalDialog(open: boolean, onClose: () => void) {
  const ref = useRef<HTMLDialogElement>(null)
  const pressedOnBackdrop = useRef(false)
  const openRef = useRef(open)

  useLayoutEffect(() => {
    openRef.current = open
  })

  useEffect(() => {
    const dialog = ref.current
    if (!open || !dialog) return
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
    if (!dialog.open) dialog.showModal()
    pushModal(dialog)
    return () => {
      removeModal(dialog)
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
    // Браузер закрыл окно сам: сообщаем родителю, а если он окно не закрыл — открываем снова
    onClose: () => {
      if (!openRef.current) return
      onClose()
      window.setTimeout(() => {
        const dialog = ref.current
        if (openRef.current && dialog?.isConnected && !dialog.open) dialog.showModal()
      })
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
