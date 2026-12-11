import { useEffect, useRef } from 'react'
import {
  participantKey,
  useCallUi,
  useStableParticipants,
  type CallParticipantView,
} from '@/features/call/model'
import { Button, Icon } from '@/shared/ui'
import { ParticipantTile } from '../ParticipantTile'
import { useElementSize } from '../lib/useElementSize'
import styles from './ScreenStage.module.css'

export interface ScreenStageProps {
  sharer: CallParticipantView
  stream: MediaStream | null
  participants: readonly CallParticipantView[]
  dimmed?: boolean
  onStop: () => void
}

/**
 * Показ экрана (E4/E5): область с картинкой (contain) и лента компактных плиток —
 * справа столбцом, если область шире, чем высокая, иначе снизу строкой.
 * У показывающего вместо картинки — «Вы показываете экран» и «Остановить показ».
 */
export function ScreenStage({
  sharer,
  stream,
  participants,
  dimmed = false,
  onStop,
}: ScreenStageProps) {
  const ordered = useStableParticipants(participants)
  const [ref, size] = useElementSize<HTMLDivElement>()
  const side = size.width > size.height

  return (
    <div
      ref={ref}
      className={styles.layout}
      data-strip={side ? 'side' : 'bottom'}
      data-dimmed={dimmed || undefined}
    >
      {sharer.isSelf ? (
        <section className={styles.screen} aria-label="Ваш показ экрана">
          <div className={styles.selfShare}>
            <span className={styles.selfIcon}>
              <Icon name="screenShare" size={24} />
            </span>
            <h2 className={styles.selfTitle}>Вы показываете экран</h2>
            <p className={styles.selfText}>Качество зависит от вашего интернета</p>
            <Button variant="danger" iconLeft="screenShareOff" onClick={onStop}>
              Остановить показ
            </Button>
          </div>
        </section>
      ) : (
        <RemoteScreen sharer={sharer} stream={stream} />
      )}
      <div role="list" aria-label="Участники звонка" className={styles.strip}>
        {ordered.map((p) => (
          <div key={participantKey(p)} role="listitem" className={styles.stripItem}>
            <ParticipantTile participant={p} variant="compact" dimmed={dimmed} />
          </div>
        ))}
      </div>
    </div>
  )
}

function RemoteScreen({
  sharer,
  stream,
}: {
  sharer: CallParticipantView
  stream: MediaStream | null
}) {
  const panelRef = useRef<HTMLElement>(null)
  const videoRef = useRef<HTMLVideoElement>(null)
  const fullscreen = useCallUi((s) => s.fullscreen)
  const setFullscreen = useCallUi((s) => s.setFullscreen)

  useEffect(() => {
    const video = videoRef.current
    if (video) video.srcObject = stream
  }, [stream])

  // Выход из полноэкранного режима по Esc делает браузер — следим за ним
  useEffect(() => {
    const onChange = () => setFullscreen(document.fullscreenElement === panelRef.current)
    document.addEventListener('fullscreenchange', onChange)
    return () => {
      document.removeEventListener('fullscreenchange', onChange)
      setFullscreen(false)
    }
  }, [setFullscreen])

  // Браузер может отказать (нет жеста, запрет политикой) — тогда просто остаёмся как есть
  const toggleFullscreen = () => {
    const request = document.fullscreenElement
      ? document.exitFullscreen()
      : panelRef.current?.requestFullscreen()
    request?.catch(() => setFullscreen(document.fullscreenElement === panelRef.current))
  }

  // Fullscreen API для элементов есть не везде (iOS Safari на iPhone) — тогда без кнопки
  const canFullscreen =
    typeof document !== 'undefined' &&
    document.fullscreenEnabled === true &&
    typeof HTMLElement.prototype.requestFullscreen === 'function'

  return (
    <section ref={panelRef} className={styles.screen} aria-label={`Экран: ${sharer.name}`}>
      <header className={styles.screenHeader}>
        <Icon name="screenShare" size={20} className={styles.screenIcon} />
        <span className={styles.screenTitle}>Экран: {sharer.name}</span>
        {canFullscreen && (
          <Button
            variant="secondary"
            size="s"
            iconLeft={fullscreen ? 'minimize' : 'maximize'}
            onClick={toggleFullscreen}
          >
            {fullscreen ? 'Выйти из полноэкранного режима' : 'На весь экран'}
          </Button>
        )}
      </header>
      <div className={styles.picture}>
        {stream ? (
          <video
            ref={videoRef}
            className={styles.video}
            autoPlay
            playsInline
            muted
            aria-label={`Экран участника ${sharer.name}`}
          />
        ) : (
          <div className={styles.placeholder}>
            <Icon name="monitor" size={24} />
            <span>Изображение экрана загружается…</span>
          </div>
        )}
      </div>
    </section>
  )
}
