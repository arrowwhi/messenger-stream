import { useNavigate } from 'react-router'
import { useLogout } from '@/features/auth'
import { THEME_OPTIONS } from '@/shared/theme/options'
import { useTheme } from '@/shared/theme/useTheme'
import { Button, EmptyState, IconButton, Segmented, SettingsRow } from '@/shared/ui'
import styles from './SettingsPage.module.css'

/** Заглушка настроек (этап 1+): пока только выбор темы. */
export function SettingsPage() {
  const navigate = useNavigate()
  const { preference, setPreference } = useTheme()
  const { logout, pending } = useLogout()
  return (
    <section className={styles.page}>
      <header className={styles.header}>
        <IconButton
          icon="arrowLeft"
          label="Назад к чатам"
          className={styles.back}
          onClick={() => navigate('/chats')}
        />
        <h1 className={styles.title}>Настройки</h1>
      </header>
      <div className={styles.body}>
        <h2 className={styles.section}>Оформление</h2>
        <SettingsRow
          title="Тема"
          control={
            <Segmented
              ariaLabel="Тема оформления"
              options={THEME_OPTIONS}
              value={preference}
              onChange={setPreference}
            />
          }
        />
        <EmptyState
          size="panel"
          icon="settings"
          title="Остальное — позже"
          text="Профиль, уведомления и приглашения появятся на следующих этапах"
        />
        <Button
          variant="dangerText"
          iconLeft="logOut"
          loading={pending}
          className={styles.logout}
          onClick={() => void logout()}
        >
          Выйти
        </Button>
      </div>
    </section>
  )
}
