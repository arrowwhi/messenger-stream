import { EmptyState, Logo } from '@/shared/ui'
import styles from './GuestPage.module.css'

/** Заглушка входа гостя по ссылке /g/:token (этап 7). */
export function GuestPage() {
  return (
    <div className={styles.page}>
      <Logo size="l" />
      <EmptyState
        icon="phone"
        title="Вход в звонок по ссылке"
        text="Гостевые ссылки появятся на этапе 7"
        headingLevel="h1"
      />
    </div>
  )
}
