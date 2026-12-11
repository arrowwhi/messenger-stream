import { useState } from 'react'
import { useNotificationSettings } from '@/features/notifications'
import { Icon, IconButton } from '@/shared/ui'
import { dismissPrompt, usePromptMoment } from '../model/promptState'
import styles from './NotificationPrompt.module.css'

/**
 * Баннер C3 «Включить уведомления о новых сообщениях и звонках?» над списком чатов.
 * Показывается, если браузер ещё не спрашивал разрешение, баннер не закрывали и
 * пользователь уже отправил сообщение в этой вкладке. Разрешение запрашивается только
 * по нажатию «Включить» (жест пользователя); при `denied` и без поддержки баннера нет.
 */
export function NotificationPrompt() {
  const { permission, setEnabled } = useNotificationSettings()
  const moment = usePromptMoment()
  // После «Включить» баннер прячется, даже если окно разрешения закрыли без ответа.
  const [asked, setAsked] = useState(false)

  if (!moment || asked || permission !== 'default') return null

  return (
    <div className={styles.banner} role="region" aria-label="Уведомления">
      <Icon name="bell" size={16} className={styles.icon} />
      <span className={styles.text}>Включить уведомления о новых сообщениях и звонках?</span>
      <button
        type="button"
        className={styles.action}
        onClick={() => {
          setAsked(true)
          void setEnabled(true)
        }}
      >
        Включить
      </button>
      <IconButton icon="close" label="Не включать уведомления" size={32} onClick={dismissPrompt} />
    </div>
  )
}
