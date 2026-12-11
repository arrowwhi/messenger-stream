import { useEffect, type RefObject } from 'react'

/**
 * Фокус в поле при открытии окна. Modal открывает <dialog> в своём эффекте (после
 * эффектов содержимого), и браузер ставит фокус на первую кнопку шапки — поэтому
 * переводим фокус следующей задачей, когда окно уже открыто.
 */
export function useFocusOnOpen(ref: RefObject<HTMLElement | null>, active: boolean): void {
  useEffect(() => {
    if (!active) return
    const timer = window.setTimeout(() => ref.current?.focus())
    return () => window.clearTimeout(timer)
  }, [ref, active])
}
