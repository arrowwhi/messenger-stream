import { useCallActions, useCallSnapshot } from '@/features/call/model'
import { Button, Icon, Spinner } from '@/shared/ui'
import styles from './CallBanners.module.css'

/**
 * Баннеры над плитками: свой обрыв связи (E9) и «Включить звук», когда браузер
 * заблокировал воспроизведение. Смена состояния связи зачитывается (aria-live).
 */
export function CallBanners() {
  const phase = useCallSnapshot((s) => s.phase)
  const audioBlocked = useCallSnapshot((s) => s.audioBlocked)
  const actions = useCallActions()

  return (
    <div className={styles.banners}>
      <div role="status" aria-live="polite" className={styles.live}>
        {phase === 'reconnecting' && (
          <div className={styles.banner} data-tone="warning">
            <Spinner size={16} />
            <span className={styles.text}>Соединение потеряно. Переподключаемся…</span>
          </div>
        )}
        {phase === 'failed' && (
          <div className={styles.banner} data-tone="danger">
            <Icon name="warning" size={16} />
            <span className={styles.text}>Не удалось переподключиться</span>
          </div>
        )}
      </div>
      {phase === 'failed' && (
        <div className={styles.failedActions}>
          <Button variant="primary" iconLeft="refresh" onClick={() => actions.retry()}>
            Попробовать снова
          </Button>
          <Button variant="dangerText" onClick={() => actions.leave()}>
            Выйти
          </Button>
        </div>
      )}
      {audioBlocked && (
        <div className={styles.banner} data-tone="warning">
          <Icon name="speaker" size={16} />
          <span className={styles.text}>Браузер не дал включить звук собеседников</span>
          {/* resumeAudio — синхронно из обработчика нажатия: это и есть жест пользователя */}
          <Button variant="secondary" size="s" onClick={() => actions.resumeAudio()}>
            Включить звук
          </Button>
        </div>
      )}
    </div>
  )
}
