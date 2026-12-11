import { useCallback, useState } from 'react'

export interface ElementSize {
  width: number
  height: number
}

/** Размер элемента (ResizeObserver): ref-колбэк и текущие ширина и высота. */
export function useElementSize<T extends HTMLElement>(): [(node: T | null) => void, ElementSize] {
  const [size, setSize] = useState<ElementSize>({ width: 0, height: 0 })

  const ref = useCallback((node: T | null) => {
    if (!node) return
    const update = () => {
      const rect = node.getBoundingClientRect()
      setSize((prev) =>
        prev.width === rect.width && prev.height === rect.height
          ? prev
          : { width: rect.width, height: rect.height },
      )
    }
    update()
    const observer = new ResizeObserver(update)
    observer.observe(node)
    // React 19: колбэк-ref может вернуть функцию очистки
    return () => observer.disconnect()
  }, [])

  return [ref, size]
}
