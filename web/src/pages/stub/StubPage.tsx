import { ServerStatus } from '../../shared/ui/ServerStatus'
import { ThemeSwitcher } from '../../shared/ui/ThemeSwitcher'
import styles from './StubPage.module.css'

/** Временная страница этапа 0: проверка, что сборка и выкатка работают. */
export function StubPage() {
  return (
    <main className={styles.page}>
      <section className={styles.card} aria-labelledby="stub-title">
        <div className={styles.logo} aria-hidden="true">
          S
        </div>
        <h1 id="stub-title" className={styles.title}>
          Stream
        </h1>
        <p className={styles.lead}>Скоро здесь будет мессенджер для своих.</p>
        <ServerStatus />
        <div className={styles.divider} />
        <ThemeSwitcher />
      </section>
    </main>
  )
}
