import { THEME_OPTIONS } from '@/shared/theme/options'
import { useTheme } from '@/shared/theme/useTheme'
import { Segmented, ServerStatus, TextLink } from '@/shared/ui'
import { BaseSection } from './BaseSection'
import { FeedbackSection } from './FeedbackSection'
import { FoundationSection } from './FoundationSection'
import styles from './DevUi.module.css'

/** Витрина компонентов /__ui — только в режиме разработки. */
export function DevUiPage() {
  const { preference, setPreference } = useTheme()

  return (
    <div className={styles.page}>
      <header className={styles.topBar}>
        <h1 className={styles.topTitle}>Витрина компонентов</h1>
        <Segmented
          ariaLabel="Тема оформления"
          size="s"
          options={THEME_OPTIONS}
          value={preference}
          onChange={setPreference}
        />
      </header>
      <nav className={styles.nav} aria-label="Разделы витрины">
        <TextLink href="#foundation">Основа</TextLink>
        <TextLink href="#base">База</TextLink>
        <TextLink href="#shell">Каркас и обратная связь</TextLink>
        <TextLink to="/__ui/shell">Демонстрация каркаса</TextLink>
        <TextLink to="/__ui/call">Экраны звонка</TextLink>
      </nav>
      <main className={styles.content}>
        <FoundationSection />
        <BaseSection />
        <FeedbackSection />
        <div className={styles.footerNote}>
          <ServerStatus />
        </div>
      </main>
    </div>
  )
}
