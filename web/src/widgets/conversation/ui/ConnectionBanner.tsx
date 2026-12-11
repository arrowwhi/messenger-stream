import { Spinner } from '@/shared/ui'
import styles from './ConnectionBanner.module.css'

/** Баннер «Нет соединения» под шапкой (DESIGN.md §2.2 «Баннер состояния», B5). */
export function ConnectionBanner() {
  return (
    <div className={styles.banner} role="status">
      <Spinner size={16} />
      <span>Нет соединения. Переподключаемся…</span>
    </div>
  )
}
