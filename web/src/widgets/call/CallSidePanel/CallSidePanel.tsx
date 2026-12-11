import { useEffect } from 'react'
import {
  countUnread,
  isChatAvailable,
  participantKey,
  useCallSnapshot,
  useCallUi,
  useStableParticipants,
  type CallPanelTab,
  type CallParticipantView,
} from '@/features/call/model'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Avatar, Button, Icon, IconButton, Modal, TabPanel, Tabs, Tag } from '@/shared/ui'
import { CallChat } from '../CallChat'
import styles from './CallSidePanel.module.css'
import { useMountedOpen } from '../lib/useMountedOpen'

/**
 * Панель «Участники / Чат звонка» (DESIGN.md §2.3, F5). Десктоп — правая панель 360 px
 * (раскладку рядом/поверх задаёт CallStage), мобильный — нижний лист; с открытым чатом
 * лист занимает 70% высоты. Вкладка чата — только когда в звонке есть гость.
 */
export function CallSidePanel() {
  const panel = useCallUi((s) => s.panel)
  const openPanel = useCallUi((s) => s.openPanel)
  const closePanel = useCallUi((s) => s.closePanel)
  const chatSeenId = useCallUi((s) => s.chatSeenId)
  const kind = useCallSnapshot((s) => s.kind)
  const participants = useCallSnapshot((s) => s.participants)
  const messages = useCallSnapshot((s) => s.chat.messages)
  const isMobile = useIsMobile()
  const sheetOpen = useMountedOpen(panel !== null)

  const chatAvailable = isChatAvailable({ kind, participants })
  const tab: CallPanelTab = chatAvailable && panel === 'chat' ? 'chat' : 'participants'
  const unread = chatAvailable && tab !== 'chat' ? countUnread(messages, chatSeenId) : 0

  // Гость ушёл — вкладки чата больше нет
  useEffect(() => {
    if (panel === 'chat' && !chatAvailable) openPanel('participants')
  }, [panel, chatAvailable, openPanel])

  if (kind === 'direct') return null

  const content = chatAvailable ? (
    <Tabs
      tabs={[
        { id: 'participants', label: 'Участники' },
        { id: 'chat', label: 'Чат звонка', badge: unread },
      ]}
      value={tab}
      onChange={(id) => openPanel(id as CallPanelTab)}
      ariaLabel="Панель звонка"
      className={styles.tabs}
    >
      <TabPanel id="participants" className={styles.tabPanel}>
        <ParticipantList participants={participants} />
      </TabPanel>
      <TabPanel id="chat" className={styles.tabPanel}>
        <CallChat active={panel === 'chat'} />
      </TabPanel>
    </Tabs>
  ) : (
    <ParticipantList participants={participants} />
  )

  if (isMobile) {
    return (
      <Modal
        open={sheetOpen}
        onClose={closePanel}
        title={chatAvailable ? 'Звонок' : `Участники · ${participants.length}`}
        mobile="sheet"
        className={styles.sheet}
      >
        <div className={styles.sheetBody} data-tab={tab}>
          {content}
        </div>
      </Modal>
    )
  }

  if (panel === null) return null

  return (
    <aside className={styles.panel} aria-labelledby="call-panel-title">
      <header className={styles.header}>
        <h2 id="call-panel-title" className={styles.title}>
          {chatAvailable ? 'Звонок' : `Участники · ${participants.length}`}
        </h2>
        <IconButton icon="close" label="Закрыть панель" onClick={closePanel} />
      </header>
      {content}
    </aside>
  )
}

function ParticipantList({ participants }: { participants: readonly CallParticipantView[] }) {
  const ordered = useStableParticipants(participants)
  const isMobile = useIsMobile()
  const isGuest = useCallSnapshot((s) => s.self.isGuest)
  const setGuestLinkOpen = useCallUi((s) => s.setGuestLinkOpen)

  return (
    <div className={styles.participants}>
      {isMobile && !isGuest && (
        <Button
          variant="secondary"
          size="l"
          iconLeft="link"
          fullWidth
          aria-haspopup="dialog"
          className={styles.invite}
          onClick={() => setGuestLinkOpen(true)}
        >
          Пригласить гостя
        </Button>
      )}
      <ul className={styles.list} aria-label="Участники звонка">
        {ordered.map((p) => (
          <li key={participantKey(p)} className={styles.member}>
            <Avatar
              name={p.name}
              colorKey={participantKey(p)}
              size={32}
              speaking={p.speaking && !p.muted}
            />
            <span className={styles.memberName}>{p.name}</span>
            {p.isGuest && <Tag>Гость</Tag>}
            {p.isSelf && <Tag tone="accent">Вы</Tag>}
            <MicState participant={p} />
          </li>
        ))}
      </ul>
    </div>
  )
}

function MicState({ participant: p }: { participant: CallParticipantView }) {
  if (p.connection !== 'connected') {
    return (
      <span className={styles.mic} data-state="lost">
        <Icon name="offline" size={20} label="Переподключается" />
      </span>
    )
  }
  if (!p.micAvailable || p.muted) {
    return (
      <span className={styles.mic} data-state="off">
        <Icon
          name="micOff"
          size={20}
          label={p.micAvailable ? 'Микрофон выключен' : 'Без микрофона'}
        />
      </span>
    )
  }
  return (
    <span className={styles.mic} data-state={p.speaking ? 'speaking' : 'on'}>
      <Icon name="mic" size={20} label={p.speaking ? 'Говорит' : 'Микрофон включён'} />
    </span>
  )
}
