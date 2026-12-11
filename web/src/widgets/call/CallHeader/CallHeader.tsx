import { useCallSnapshot, useCallUi, useElapsed } from '@/features/call/model'
import { IconButton } from '@/shared/ui'
import styles from './CallHeader.module.css'

/** Шапка звонка (DESIGN.md §2.3): название, таймер, «N из 5», «Свернуть». */
export function CallHeader() {
  const title = useCallSnapshot((s) => s.title)
  const startedAt = useCallSnapshot((s) => s.startedAt)
  const count = useCallSnapshot((s) => s.participants.length)
  const capacity = useCallSnapshot((s) => s.capacity)
  const kind = useCallSnapshot((s) => s.kind)
  const isGuest = useCallSnapshot((s) => s.self.isGuest)
  const setCollapsed = useCallUi((s) => s.setCollapsed)
  const elapsed = useElapsed(startedAt)

  return (
    <header className={styles.header}>
      <div className={styles.titleBlock}>
        <h1 className={styles.title}>{title ?? 'Звонок'}</h1>
        <p className={styles.meta}>
          <time className={styles.timer} aria-label={`Длительность ${elapsed}`}>
            {elapsed}
          </time>
          {kind !== 'direct' && (
            <>
              <span aria-hidden="true"> · </span>
              <span>
                {count} из {capacity}
              </span>
            </>
          )}
        </p>
      </div>
      {!isGuest && (
        <IconButton icon="minimize" label="Свернуть звонок" onClick={() => setCollapsed(true)} />
      )}
    </header>
  )
}
