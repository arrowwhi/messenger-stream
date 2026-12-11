import { Button, EmptyState, Skeleton } from '@/shared/ui'
import styles from './Conversation.module.css'

export interface ConversationPlaceholderProps {
  /** Ошибка загрузки чата: показать «Повторить». */
  onRetry?: () => void
}

/** Чат ещё не загружен (прямая ссылка) — скелетон; ошибка — «Не удалось загрузить». */
export function ConversationPlaceholder({ onRetry }: ConversationPlaceholderProps) {
  return (
    <section className={styles.pane} aria-busy={!onRetry || undefined}>
      <div className={styles.headerSkeleton} aria-hidden="true">
        <Skeleton variant="circle" size={40} />
        <Skeleton width={160} />
      </div>
      {onRetry ? (
        <div className={styles.center}>
          <EmptyState
            icon="warning"
            title="Не удалось загрузить"
            text="Проверьте соединение и попробуйте ещё раз"
            action={
              <Button variant="secondary" iconLeft="refresh" onClick={onRetry}>
                Повторить
              </Button>
            }
          />
        </div>
      ) : (
        <div className={styles.feedSkeleton} aria-hidden="true">
          <Skeleton variant="bubble" width="45%" />
          <Skeleton variant="bubble" width="60%" className={styles.own} />
          <Skeleton variant="bubble" width="35%" />
          <Skeleton variant="bubble" width="50%" className={styles.own} />
        </div>
      )}
    </section>
  )
}
