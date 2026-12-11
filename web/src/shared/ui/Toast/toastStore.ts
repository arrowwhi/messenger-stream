// Хранилище тостов вне React: показать тост можно из любого места (toast.show),
// а ToastViewport подписывается через useSyncExternalStore.

export type ToastTone = 'neutral' | 'success' | 'error'

export interface ToastAction {
  label: string
  onClick: () => void
}

export interface ToastOptions {
  tone?: ToastTone
  text: string
  action?: ToastAction
  /** Сколько показывать, мс. По умолчанию 4 с, с действием или ошибкой — 6 с. */
  duration?: number
}

export interface ToastItem {
  id: number
  tone: ToastTone
  text: string
  action?: ToastAction
  duration: number
}

/** Больше трёх тостов одновременно не показываем — старые уходят. */
const MAX_VISIBLE = 3

let items: ToastItem[] = []
let nextId = 1
const listeners = new Set<() => void>()

function emit() {
  listeners.forEach((listener) => listener())
}

export const toast = {
  /** Показать тост; возвращает id для досрочного закрытия. */
  show({ tone = 'neutral', text, action, duration }: ToastOptions): number {
    const id = nextId++
    const fallback = action || tone === 'error' ? 6000 : 4000
    items = [...items, { id, tone, text, action, duration: duration ?? fallback }].slice(
      -MAX_VISIBLE,
    )
    emit()
    return id
  },
  dismiss(id: number) {
    const next = items.filter((item) => item.id !== id)
    if (next.length === items.length) return
    items = next
    emit()
  },
}

export function getToasts(): ToastItem[] {
  return items
}

export function subscribeToasts(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}
