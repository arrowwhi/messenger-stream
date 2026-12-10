import { useSyncExternalStore } from 'react'
import {
  getThemeSnapshot,
  setThemePreference,
  subscribeTheme,
  type ThemePreference,
  type ThemeSnapshot,
} from './theme'

export interface ThemeState extends ThemeSnapshot {
  setPreference: (next: ThemePreference) => void
}

export function useTheme(): ThemeState {
  const snapshot = useSyncExternalStore(subscribeTheme, getThemeSnapshot)
  return { ...snapshot, setPreference: setThemePreference }
}
