import {
  participantKey,
  useCallActions,
  useCallSnapshot,
  useCallUi,
  useElapsed,
  useStableParticipants,
} from '@/features/call/model'
import { Avatar, Button, Icon, IconButton, Spinner } from '@/shared/ui'
import styles from './CollapsedCallBar.module.css'

/**
 * Свёрнутый звонок (E6): полоса для слота callBar каркаса — на десктопе над шапкой чата,
 * на мобильном 48 px вверху. Название, таймер, стопка аватаров с кольцом говорящего,
 * микрофон, «Развернуть», «Выйти»; при обрыве — «Переподключаемся…».
 */
export function CollapsedCallBar() {
  const title = useCallSnapshot((s) => s.title)
  const phase = useCallSnapshot((s) => s.phase)
  const startedAt = useCallSnapshot((s) => s.startedAt)
  const micStatus = useCallSnapshot((s) => s.mic.status)
  const participants = useCallSnapshot((s) => s.participants)
  const sharing = useCallSnapshot((s) => s.screen.sharerPeerId !== null)
  const kind = useCallSnapshot((s) => s.kind)
  const ordered = useStableParticipants(participants)
  const actions = useCallActions()
  const setCollapsed = useCallUi((s) => s.setCollapsed)
  const elapsed = useElapsed(startedAt)

  const lost = phase === 'reconnecting' || phase === 'failed'
  const micUsable = micStatus === 'on' || micStatus === 'muted'
  const micOn = micStatus === 'on'

  return (
    <section className={styles.bar} data-lost={lost || undefined} aria-label="Свёрнутый звонок">
      <Icon name="phone" size={16} className={styles.phone} />
      <span className={styles.title}>{title ?? 'Звонок'}</span>
      {sharing && (
        <span className={styles.screen}>
          <Icon name="screenShare" size={16} label="Идёт показ экрана" />
        </span>
      )}
      <span className={styles.spacer} />
      <span role="status" className={styles.status}>
        {lost ? (
          <>
            <Spinner size={16} />
            <span className={styles.lostText}>
              {phase === 'failed' ? 'Нет связи' : 'Переподключаемся…'}
            </span>
          </>
        ) : (
          <time className={styles.timer}>{elapsed}</time>
        )}
      </span>
      <span className={styles.stack} aria-hidden="true">
        {ordered.slice(0, 5).map((p) => (
          <Avatar
            key={participantKey(p)}
            name={p.name}
            colorKey={participantKey(p)}
            size={24}
            speaking={p.speaking && !p.muted}
            className={styles.stackAvatar}
          />
        ))}
      </span>
      <IconButton
        icon={micOn ? 'mic' : 'micOff'}
        label="Микрофон"
        size={32}
        aria-pressed={micOn}
        disabled={!micUsable}
        className={styles.mic}
        data-muted={micStatus === 'muted' || undefined}
        onClick={() => actions.toggleMic()}
      />
      <IconButton
        icon="maximize"
        label="Развернуть звонок"
        size={32}
        className={styles.icon}
        onClick={() => setCollapsed(false)}
      />
      <Button variant="danger" size="s" className={styles.leave} onClick={() => actions.leave()}>
        {kind === 'direct' ? 'Завершить' : 'Выйти'}
      </Button>
    </section>
  )
}
