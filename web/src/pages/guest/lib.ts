import { useEffect, useState } from 'react'

/** Сколько секунд осталось до `deadline` (мс, Date.now()); 0 — уже можно. Тикает раз в 250 мс. */
export function useSecondsUntil(deadline: number | null): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (deadline === null) return
    const tick = () => setNow(Date.now())
    tick()
    const id = window.setInterval(() => {
      tick()
      if (Date.now() >= deadline) window.clearInterval(id)
    }, 250)
    return () => window.clearInterval(id)
  }, [deadline])
  return deadline === null ? 0 : Math.max(0, Math.ceil((deadline - now) / 1000))
}

/** «через 45 с», «через 2 мин» — число и единица через неразрывный пробел. */
export function formatRetryIn(seconds: number): string {
  const s = Math.max(1, Math.ceil(seconds))
  if (s < 60) return `через ${s}\u00a0с`
  return `через ${Math.ceil(s / 60)}\u00a0мин`
}

/** «Анна», «Анна и Олег», «Анна, Олег и Маша». */
export function listNames(names: string[]): string {
  if (names.length <= 1) return names[0] ?? ''
  return `${names.slice(0, -1).join(', ')} и ${names.at(-1)}`
}

/** «1 место», «2 места», «5 мест». */
export function placesText(n: number): string {
  const mod10 = n % 10
  const mod100 = n % 100
  if (mod10 === 1 && mod100 !== 11) return `${n} место`
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${n} места`
  return `${n} мест`
}
