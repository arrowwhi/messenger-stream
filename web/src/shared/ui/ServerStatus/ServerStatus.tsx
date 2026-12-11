import { useServerStatus, type ServerStatus as Status } from '@/shared/hooks/useServerStatus'
import styles from './ServerStatus.module.css'

const LABELS: Record<Status, string> = {
  checking: 'Проверяем связь с сервером…',
  online: 'Сервер на связи',
  offline: 'Сервер недоступен',
}

/** Индикатор доступности бэкенда (по запросу к /ready). */
export function ServerStatus() {
  const status = useServerStatus()

  return (
    <p className={styles.root} role="status" aria-live="polite">
      <span className={`${styles.dot} ${styles[status]}`} aria-hidden="true" />
      {LABELS[status]}
    </p>
  )
}
