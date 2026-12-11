import { useEffect, useState } from 'react'
import { formatElapsed } from './selectors'

/** Таймер звонка от startedAt, обновляется раз в секунду. */
export function useElapsed(startedAt: string | null): string {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!startedAt) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [startedAt])
  return formatElapsed(startedAt, now)
}
