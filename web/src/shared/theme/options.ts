import type { IconName } from '@/shared/ui'
import type { ThemePreference } from './theme'

/** Варианты темы для сегментов «Светлая / Тёмная / Как в системе». */
export const THEME_OPTIONS: { value: ThemePreference; label: string; icon: IconName }[] = [
  { value: 'light', label: 'Светлая', icon: 'sun' },
  { value: 'dark', label: 'Тёмная', icon: 'moon' },
  { value: 'system', label: 'Как в системе', icon: 'monitor' },
]
