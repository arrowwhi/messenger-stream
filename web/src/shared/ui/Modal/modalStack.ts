// Стек открытых модальных <dialog> (в порядке открытия). Нужен тем, кто должен
// оставаться доступным поверх модального окна: showModal() делает инертным всё вне
// верхнего окна, поэтому ToastViewport переносит свой узел внутрь него.

const stack: HTMLDialogElement[] = []
const listeners = new Set<() => void>()

function emit() {
  listeners.forEach((listener) => listener())
}

export function pushModal(dialog: HTMLDialogElement) {
  stack.push(dialog)
  emit()
}

export function removeModal(dialog: HTMLDialogElement) {
  const index = stack.lastIndexOf(dialog)
  if (index === -1) return
  stack.splice(index, 1)
  emit()
}

/** Верхнее открытое модальное окно или null. */
export function topModal(): HTMLDialogElement | null {
  return stack.at(-1) ?? null
}

export function subscribeModals(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}
