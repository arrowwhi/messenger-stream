import { useEffect, useState } from 'react'

/**
 * open, но не раньше первого кадра после монтирования. Окно звонка может появиться
 * сразу открытым (например, страница смонтирована в фазе preparing). Modal из ui-кита
 * при монтировании открытым в StrictMode закрывает и открывает <dialog> заново, а
 * асинхронное событие close приходит в onClose — окно закрылось бы само (и для E8
 * это «Отмена»). Открывая окно обновлением, а не монтированием, этого избегаем.
 */
export function useMountedOpen(open: boolean): boolean {
  const [mounted, setMounted] = useState(false)
  useEffect(() => {
    const frame = requestAnimationFrame(() => setMounted(true))
    return () => cancelAnimationFrame(frame)
  }, [])
  return mounted && open
}
