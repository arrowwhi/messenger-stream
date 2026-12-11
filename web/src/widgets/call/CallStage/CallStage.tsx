import { useCallActions, useCallSnapshot, useCallUi } from '@/features/call/model'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Spinner } from '@/shared/ui'
import { CallBanners } from '../CallBanners'
import { CallControls } from '../CallControls'
import { CallHeader } from '../CallHeader'
import { CallSidePanel } from '../CallSidePanel'
import { GuestLinkDialog } from '../GuestLinkDialog'
import { ScreenStage } from '../ScreenStage'
import { TileGrid } from '../TileGrid'
import styles from './CallStage.module.css'

/**
 * Развёрнутый звонок (E2, E4/E5, E9, D3, F4): шапка, баннеры, плитки или показ экрана,
 * панель управления, панель «Участники / Чат звонка». Панель стоит рядом, если звонку
 * остаётся ≥ 480 px, иначе поверх с затемнением (container query).
 */
export function CallStage() {
  const phase = useCallSnapshot((s) => s.phase)
  const kind = useCallSnapshot((s) => s.kind)
  const participants = useCallSnapshot((s) => s.participants)
  const screen = useCallSnapshot((s) => s.screen)
  const isGuest = useCallSnapshot((s) => s.self.isGuest)
  const actions = useCallActions()
  const panel = useCallUi((s) => s.panel)
  const closePanel = useCallUi((s) => s.closePanel)
  const isMobile = useIsMobile()

  const dimmed = phase === 'reconnecting' || phase === 'failed'
  const sharer = participants.find((p) => p.peerId === screen.sharerPeerId)
  const alone = kind === 'group' && !isGuest && participants.length === 1
  const asideOpen = panel !== null && kind !== 'direct' && !isMobile

  let content
  if (phase === 'joining' && participants.length === 0) {
    content = (
      <div className={styles.joining} role="status">
        <Spinner size={32} />
        <span>Подключаемся…</span>
      </div>
    )
  } else if (sharer) {
    content = (
      <ScreenStage
        sharer={sharer}
        stream={screen.stream}
        participants={participants}
        dimmed={dimmed}
        onStop={() => actions.stopScreenShare()}
      />
    )
  } else {
    content = <TileGrid participants={participants} dimmed={dimmed} />
  }

  return (
    <div className={styles.stage} data-aside={asideOpen || undefined}>
      <section className={styles.main} aria-label="Звонок">
        <CallHeader />
        <CallBanners />
        <div className={styles.body}>
          <div className={styles.content}>
            {alone && (
              <p className={styles.alone}>Вы первый. Остальные увидят плашку в чате группы</p>
            )}
            {content}
          </div>
          <div className={styles.dock}>
            <CallControls />
          </div>
        </div>
      </section>
      {asideOpen && <div className={styles.backdrop} aria-hidden="true" onClick={closePanel} />}
      <div className={styles.aside}>
        <CallSidePanel />
      </div>
      {!isGuest && <GuestLinkDialog />}
    </div>
  )
}
