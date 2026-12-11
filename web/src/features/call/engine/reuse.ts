// Сохранение ссылок снимка: новое значение, равное прежнему по содержимому, заменяется
// прежним. Сравниваются только простые объекты и массивы (на любую глубину); всё прочее
// (MediaStream, функции, классы) — по ссылке. Так снимок звонка и его части остаются той же
// ссылкой, пока ничего не менялось, а селекторы экранов не перерисовывают лишнего.

function isPlainObject(v: unknown): v is Record<string, unknown> {
  if (typeof v !== 'object' || v === null) return false
  const proto = Object.getPrototypeOf(v) as unknown
  return proto === Object.prototype || proto === null
}

/** `next`, в котором равные по содержимому части заменены частями `prev`. */
export function reuse<T>(prev: T, next: T): T {
  if (Object.is(prev, next)) return prev
  if (Array.isArray(prev) && Array.isArray(next)) {
    let same = prev.length === next.length
    const out = next.map((item: unknown, i) => {
      const kept = i < prev.length ? reuse(prev[i] as unknown, item) : item
      if (kept !== prev[i]) same = false
      return kept
    })
    return (same ? prev : out) as T
  }
  if (isPlainObject(prev) && isPlainObject(next)) {
    const prevKeys = Object.keys(prev)
    const nextKeys = Object.keys(next)
    let same = prevKeys.length === nextKeys.length
    const out: Record<string, unknown> = {}
    for (const key of nextKeys) {
      const kept = key in prev ? reuse(prev[key], next[key]) : next[key]
      if (kept !== prev[key]) same = false
      out[key] = kept
    }
    return (same ? prev : out) as T
  }
  return next
}
