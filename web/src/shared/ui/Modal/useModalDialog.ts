import { useEffect, useLayoutEffect, useRef, type MouseEvent, type SyntheticEvent } from 'react'
import { pushModal, removeModal } from './modalStack'

/**
 * Управляет нативным <dialog> в модальном режиме (showModal): ловушка фокуса и
 * инертность остальной страницы — от браузера; Esc и клик по затемнению вызывают
 * onClose; при закрытии фокус возвращается туда, где был до открытия.
 *
 * Открыто окно или нет, решает только проп open. Если браузер закрыл <dialog> сам
 * (в Chrome повторный Esc без действия пользователя между нажатиями присылает
 * неотменяемый cancel и закрывает окно), а родитель оставил open === true
 * (например, ConfirmDialog во время загрузки), окно открывается снова.
 *
 * onClose вызывается один раз на одно действие: при неотменяемом cancel о закрытии
 * сообщает только обработчик close. Событие close приходит асинхронно, поэтому
 * устаревшее (окно уже открыто снова — так бывает в StrictMode, где эффект
 * запускается дважды и очистка успевает вызвать close()) пропускается.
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
    onCancel: (event: SyntheticEvent<HTMLDialogElement, Event>) => {
      // Событие вложенного окна (по дереву React оно доходит и сюда) — не наше
      if (event.target !== event.currentTarget) return
      // Неотменяемый cancel: браузер всё равно закроет окно, о закрытии сообщит onClose ниже
      if (!event.nativeEvent.cancelable) return
      event.preventDefault()
      onClose()
    },
    // Браузер закрыл окно сам: сообщаем родителю, а если он окно не закрыл — открываем снова
    onClose: (event: SyntheticEvent<HTMLDialogElement, Event>) => {
      if (event.target !== event.currentTarget) return
      // Окно закрыто по пропу open или событие устарело: окно уже открыто снова
      if (!openRef.current || event.currentTarget.open) return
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
