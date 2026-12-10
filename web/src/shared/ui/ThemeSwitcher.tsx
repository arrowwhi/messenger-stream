import { useTheme } from '../theme/useTheme'
import type { ThemePreference } from '../theme/theme'
import styles from './ThemeSwitcher.module.css'

const OPTIONS: { value: ThemePreference; label: string }[] = [
  { value: 'light', label: 'Светлая' },
  { value: 'dark', label: 'Тёмная' },
  { value: 'system', label: 'Как в системе' },
]

/** Переключатель темы: сегментированный контрол из трёх вариантов. */
export function ThemeSwitcher() {
  const { preference, setPreference } = useTheme()

  return (
    <div className={styles.root} role="group" aria-label="Тема оформления">
      {OPTIONS.map((option) => {
        const selected = option.value === preference
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={selected}
            className={selected ? `${styles.option} ${styles.selected}` : styles.option}
            onClick={() => setPreference(option.value)}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}
