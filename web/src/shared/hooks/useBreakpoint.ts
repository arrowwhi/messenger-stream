import { useSyncExternalStore } from 'react'
import { BREAKPOINTS, MOBILE_QUERY, type Breakpoint } from '../config/breakpoints'
import { useMediaQuery } from './useMediaQuery'

// Диапазоны от широкого к узкому: первый совпавший min-width и есть текущий.
const ORDER = (Object.keys(BREAKPOINTS) as Breakpoint[]).reverse()
const queries = ORDER.map((name) => window.matchMedia(`(min-width: ${BREAKPOINTS[name]}px)`))

function current(): Breakpoint {
  const index = queries.findIndex((query) => query.matches)
  return ORDER[index] ?? 'xs'
}

function subscribe(onChange: () => void) {
  queries.forEach((query) => query.addEventListener('change', onChange))
  return () => queries.forEach((query) => query.removeEventListener('change', onChange))
}

/** Текущий диапазон ширины из DESIGN.md §1.4: xs, sm, md, lg, xl, xxl. */
export function useBreakpoint(): Breakpoint {
  return useSyncExternalStore(subscribe, current)
}

/** Мобильная раскладка (< 768 px). */
export function useIsMobile(): boolean {
  return useMediaQuery(MOBILE_QUERY)
}
