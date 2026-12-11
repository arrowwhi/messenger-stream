import { useId, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { useLogout } from '@/features/auth'
import { InvitesSection } from '@/features/invites'
import { ProfileForm } from '@/features/profile'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { THEME_OPTIONS } from '@/shared/theme/options'
import { useTheme } from '@/shared/theme/useTheme'
import { Button, ConfirmDialog, Modal, Segmented, SettingsRow } from '@/shared/ui'
import { NotificationsSettings } from './NotificationsSettings'
import styles from './SettingsPage.module.css'

/** Раздел настроек с заголовком h3 (h2 — заголовок окна); без содержимого раздел не показывается. */
function Section({ title, children }: { title: string; children?: ReactNode }) {
  const id = useId()
  if (children === undefined || children === null || children === false) return null
  return (
    <section className={styles.section} aria-labelledby={id}>
      <h3 id={id} className={styles.sectionTitle}>
        {title}
      </h3>
      {children}
    </section>
  )
}

/**
 * Настройки (DESIGN C1): профиль, оформление, уведомления, приглашения, аккаунт.
 * Десктоп — окно 480 поверх каркаса, мобильный — полноэкранная страница со стрелкой
 * «назад». Закрытие возвращает туда, откуда пришли, а при прямом заходе — к чатам.
 */
export function SettingsPage() {
  const navigate = useNavigate()
  const isMobile = useIsMobile()
  const { preference, setPreference } = useTheme()
  const { logout, pending } = useLogout()
  const [confirmLogout, setConfirmLogout] = useState(false)
  // Окно закрывается одним переходом: крестик, «назад» и Esc можно успеть нажать подряд,
  // пока роутер ещё не ушёл со страницы.
  const closingRef = useRef(false)
  const close = () => {
    if (closingRef.current) return
    closingRef.current = true
    // idx — номер записи истории, который ведёт роутер (createBrowserRouter): > 0 — до
    // настроек в этой вкладке была страница приложения. location.key для этого не
    // годится: после <Navigate replace> (вход по ссылке /settings) ключ уже не 'default',
    // а запись истории одна — navigate(-1) не сработал бы или увёл с сайта.
    const idx: unknown = (window.history.state as { idx?: unknown } | null)?.idx
    if (typeof idx === 'number' && idx > 0) void navigate(-1)
    else void navigate('/chats', { replace: true })
  }

  const handleLogout = async () => {
    // После успеха страж маршрутов уводит на /login; при ошибке useLogout показывает тост.
    await logout()
    setConfirmLogout(false)
  }

  return (
    <Modal open onClose={close} title="Настройки" width={480} mobile="page">
      <div className={styles.content}>
        <Section title="Профиль">
          <ProfileForm />
        </Section>
        <Section title="Оформление">
          <div className={styles.rows}>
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
          </div>
        </Section>
        <Section title="Уведомления">
          <div className={styles.rows}>
            <NotificationsSettings />
          </div>
        </Section>
        <Section title="Приглашения">
          <InvitesSection />
        </Section>
        <Section title="Аккаунт">
          <Button
            variant="dangerText"
            iconLeft="logOut"
            size={isMobile ? 'l' : 'm'}
            fullWidth={isMobile}
            className={styles.logout}
            onClick={() => setConfirmLogout(true)}
          >
            Выйти
          </Button>
        </Section>
      </div>
      <ConfirmDialog
        open={confirmLogout}
        title="Выйти из аккаунта?"
        confirmLabel="Выйти"
        danger
        loading={pending}
        onConfirm={() => void handleLogout()}
        onCancel={() => setConfirmLogout(false)}
      />
    </Modal>
  )
}
