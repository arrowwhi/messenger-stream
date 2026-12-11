import { useId, useRef } from 'react'
import {
  countUnread,
  firstName,
  isChatAvailable,
  useCallActions,
  useCallSnapshot,
  useCallUi,
} from '@/features/call/model'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { CountBadge, Icon, IconButton } from '@/shared/ui'
import { DeviceMenu } from '../DeviceMenu'
import styles from './CallControls.module.css'

/**
 * Панель управления звонком (DESIGN.md §2.3): микрофон и меню устройств, показ экрана,
 * участники и чат, гостевая ссылка, свернуть, «Выйти». На низком экране — вертикальная
 * справа (без «Свернуть»: она есть в шапке); на мобильном «Свернуть» тоже только в шапке.
 */
export function CallControls() {
  const actions = useCallActions()
  const isMobile = useIsMobile()
  const size = isMobile ? 48 : 40

  const kind = useCallSnapshot((s) => s.kind)
  const micStatus = useCallSnapshot((s) => s.mic.status)
  const self = useCallSnapshot((s) => s.self)
  const sharerPeerId = useCallSnapshot((s) => s.screen.sharerPeerId)
  const participants = useCallSnapshot((s) => s.participants)
  const messages = useCallSnapshot((s) => s.chat.messages)

  const panel = useCallUi((s) => s.panel)
  const openPanel = useCallUi((s) => s.openPanel)
  const closePanel = useCallUi((s) => s.closePanel)
  const chatSeenId = useCallUi((s) => s.chatSeenId)
  const deviceMenuOpen = useCallUi((s) => s.deviceMenuOpen)
  const setDeviceMenuOpen = useCallUi((s) => s.setDeviceMenuOpen)
  const setGuestLinkOpen = useCallUi((s) => s.setGuestLinkOpen)
  const setCollapsed = useCallUi((s) => s.setCollapsed)

  const chevronRef = useRef<HTMLButtonElement>(null)
  const micGroupRef = useRef<HTMLDivElement>(null)
  const screenTipId = useId()

  const direct = kind === 'direct'
  const chatAvailable = isChatAvailable({ kind, participants })
  const unread = chatAvailable && panel !== 'chat' ? countUnread(messages, chatSeenId) : 0

  // Микрофон
  const micUsable = micStatus === 'on' || micStatus === 'muted'
  const micOn = micStatus === 'on'
  const micLabel = micUsable
    ? 'Микрофон'
    : micStatus === 'pending'
      ? 'Микрофон: ждём разрешения'
      : 'Микрофон: нет доступа'
  // Нет доступа: нажатие снова запрашивает разрешение — синхронно, из обработчика нажатия
  const onMic = () => (micUsable ? actions.toggleMic() : actions.retryMicPermission())

  // Показ экрана
  const selfSharing = sharerPeerId !== null && sharerPeerId === self.peerId
  const sharer = participants.find((p) => p.peerId === sharerPeerId)
  const busyBy = sharerPeerId !== null && !selfSharing ? sharer : undefined
  const screenTip = busyBy ? `Экран уже показывает ${firstName(busyBy.name)}` : null
  const onScreen = () => {
    if (busyBy) return
    if (selfSharing) actions.stopScreenShare()
    else actions.startScreenShare()
  }

  const togglePanel = () => {
    if (panel) closePanel()
    else openPanel(unread > 0 ? 'chat' : 'participants')
  }

  const panelLabel = chatAvailable ? 'Участники и чат звонка' : 'Участники'

  return (
    <div role="group" aria-label="Управление звонком" className={styles.controls}>
      <div
        ref={micGroupRef}
        className={styles.micGroup}
        data-state={micUsable ? micStatus : 'blocked'}
      >
        <IconButton
          icon={micOn ? 'mic' : 'micOff'}
          label={micLabel}
          size={size}
          variant="secondary"
          aria-pressed={micOn}
          disabled={micStatus === 'pending'}
          className={styles.mic}
          onClick={onMic}
        />
        {!micUsable && micStatus !== 'pending' && (
          <span className={styles.micWarning} aria-hidden="true">
            <Icon name="warning" size={16} />
          </span>
        )}
        <button
          ref={chevronRef}
          type="button"
          className={styles.chevron}
          aria-label="Выбор устройства"
          title="Выбор устройства"
          aria-haspopup="menu"
          aria-expanded={deviceMenuOpen}
          onClick={() => setDeviceMenuOpen(!deviceMenuOpen)}
        >
          <Icon name="chevronDown" size={16} />
        </button>
      </div>
      {/* После капсулы, а не внутри: ref капсулы уже назначен, когда поповер открывается
          сразу при монтировании (layout-эффекты детей идут раньше ref родителя) */}
      <DeviceMenu anchorRef={micGroupRef} triggerRef={chevronRef} />

      {self.canShareScreen && (
        <span className={styles.tipWrap}>
          <IconButton
            icon={selfSharing ? 'screenShareOff' : 'screenShare'}
            label="Показ экрана"
            size={size}
            variant={selfSharing ? 'primary' : 'secondary'}
            aria-pressed={selfSharing}
            aria-disabled={busyBy ? true : undefined}
            aria-describedby={screenTip ? screenTipId : undefined}
            title={screenTip ?? 'Показ экрана'}
            className={styles.button}
            onClick={onScreen}
          />
          {screenTip && (
            <span id={screenTipId} role="tooltip" className={styles.tip}>
              {screenTip}
            </span>
          )}
        </span>
      )}

      {!direct && (
        <span className={styles.badgeWrap}>
          <IconButton
            icon="users"
            label={panelLabel}
            size={size}
            variant={panel ? 'primary' : 'secondary'}
            aria-expanded={panel !== null}
            className={styles.button}
            onClick={togglePanel}
          />
          <CountBadge
            count={unread}
            label={`Новых сообщений в чате звонка: ${unread}`}
            className={styles.badge}
          />
        </span>
      )}

      {!direct && !self.isGuest && !isMobile && (
        <IconButton
          icon="link"
          label="Пригласить гостя"
          size={size}
          variant="secondary"
          aria-haspopup="dialog"
          className={styles.button}
          onClick={() => setGuestLinkOpen(true)}
        />
      )}

      {!self.isGuest && (
        <IconButton
          icon="minimize"
          label="Свернуть звонок"
          size={size}
          variant="secondary"
          className={styles.minimize}
          onClick={() => setCollapsed(true)}
        />
      )}

      <button type="button" className={styles.leave} onClick={actions.leave}>
        <Icon name="phoneOff" size={20} />
        <span className={styles.leaveLabel}>{direct ? 'Завершить' : 'Выйти'}</span>
      </button>
    </div>
  )
}
