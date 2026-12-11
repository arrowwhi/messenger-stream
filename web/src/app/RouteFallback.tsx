import { Spinner } from '@/shared/ui'
import styles from './RouteError.module.css'

/** Пока подгружается ленивый маршрут (витрина в разработке). */
export function RouteFallback() {
  return (
    <main className={styles.fallback}>
      <Spinner size={32} label="Загрузка" />
    </main>
  )
}
