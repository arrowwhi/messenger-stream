// Точки перелома (DESIGN.md §1.4). В CSS переменные в @media не работают, поэтому
// те же числа записаны в медиазапросах модулей стилей — меняете здесь, поменяйте и там
// (поиск по «max-width: 767px», «1023px», «359px», «max-height: 499px»).

/** Нижняя граница каждого диапазона ширины, px. */
export const BREAKPOINTS = {
  xs: 0,
  sm: 360,
  md: 768,
  lg: 1024,
  xl: 1440,
  xxl: 1920,
} as const

export type Breakpoint = keyof typeof BREAKPOINTS

/** Мобильная раскладка: один экран за раз. */
export const MOBILE_QUERY = `(max-width: ${BREAKPOINTS.md - 1}px)`
/** Низкий экран (телефон в альбомной ориентации): шапки 48 px. */
export const LOW_HEIGHT_QUERY = '(max-height: 499px)'
/** Грубый указатель: область нажатия не меньше 44×44. */
export const COARSE_POINTER_QUERY = '(pointer: coarse)'
