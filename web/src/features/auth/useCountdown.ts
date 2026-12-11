import { useCallback, useEffect, useState } from 'react'

/** Обратный отсчёт в секундах (например, до повтора после 429). 0 — отсчёта нет. */
export function useCountdown(): { secondsLeft: number; start: (seconds: number) => void } {
  const [deadline, setDeadline] = useState<number | null>(null)
  const [now, setNow] = useState(0)

  useEffect(() => {
    if (deadline === null) return
    const id = window.setInterval(() => {
      const t = Date.now()
      setNow(t)
      if (t >= deadline) setDeadline(null)
    }, 250)
    return () => window.clearInterval(id)
  }, [deadline])

  const start = useCallback((seconds: number) => {
    const t = Date.now()
    setNow(t)
    setDeadline(t + Math.max(0, seconds) * 1000)
  }, [])

  const secondsLeft = deadline === null ? 0 : Math.max(0, Math.ceil((deadline - now) / 1000))
  return { secondsLeft, start }
}
