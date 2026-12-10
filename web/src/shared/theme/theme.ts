// Тема интерфейса. По умолчанию — как в системе (prefers-color-scheme); явный
// выбор пользователя хранится в localStorage. Итоговая тема ставится атрибутом
// data-theme на <html>, а цвета берутся из shared/styles/tokens.css.
//
// Тот же алгоритм повторён в inline-скрипте index.html, чтобы тема применялась
// до первой отрисовки. Меняете ключ или значения — поменяйте и там.

export type Theme = 'light' | 'dark'
export type ThemePreference = Theme | 'system'

const STORAGE_KEY = 'stream.theme'
const darkQuery = window.matchMedia('(prefers-color-scheme: dark)')

type Listener = () => void
const listeners = new Set<Listener>()

export interface ThemeSnapshot {
  /** Что выбрал пользователь: светлая, тёмная или как в системе. */
  preference: ThemePreference
  /** Тема, которая сейчас на экране. */
  theme: Theme
}

let preference: ThemePreference = readPreference()
// Снимок пересоздаётся только при изменении — это требование useSyncExternalStore.
let snapshot: ThemeSnapshot = { preference, theme: resolveTheme(preference) }

function readPreference(): ThemePreference {
  try {
    const stored = localStorage.getItem(STORAGE_KEY)
    if (stored === 'light' || stored === 'dark') return stored
  } catch {
    // localStorage недоступен (приватный режим, запрет cookie) — живём на системной теме.
  }
  return 'system'
}

function systemTheme(): Theme {
  return darkQuery.matches ? 'dark' : 'light'
}

function resolveTheme(pref: ThemePreference): Theme {
  return pref === 'system' ? systemTheme() : pref
}

function apply() {
  snapshot = { preference, theme: resolveTheme(preference) }
  document.documentElement.setAttribute('data-theme', snapshot.theme)
  listeners.forEach((listener) => listener())
}

export function getThemeSnapshot(): ThemeSnapshot {
  return snapshot
}

export function setThemePreference(next: ThemePreference) {
  preference = next
  try {
    if (next === 'system') localStorage.removeItem(STORAGE_KEY)
    else localStorage.setItem(STORAGE_KEY, next)
  } catch {
    // Выбор просто не переживёт перезагрузку.
  }
  apply()
}

export function subscribeTheme(listener: Listener): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

// Пока выбрана системная тема, следуем за сменой темы в ОС.
darkQuery.addEventListener('change', () => {
  if (preference === 'system') apply()
})

apply()
