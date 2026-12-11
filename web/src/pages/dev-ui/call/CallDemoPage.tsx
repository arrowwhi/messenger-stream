import { useEffect, useMemo, useState } from 'react'
import { AppShell } from '@/app/layouts/AppShell'
import {
  CallProvider,
  chatSeenMarker,
  isStagePhase,
  useCallSnapshot,
  useCallUi,
  type IncomingCallController,
} from '@/features/call/model'
import { CallPage } from '@/pages/call/CallPage'
import { GuestCallPage } from '@/pages/call/GuestCallPage'
import { LOW_HEIGHT_QUERY } from '@/shared/config/breakpoints'
import { useMediaQuery } from '@/shared/hooks/useMediaQuery'
import { THEME_OPTIONS } from '@/shared/theme/options'
import { useTheme } from '@/shared/theme/useTheme'
import { Button, Segmented, Spinner, TextLink, toast } from '@/shared/ui'
import { CallHost, CollapsedCallBar, IncomingCallCard } from '@/widgets/call'
import { ChatListMock, ChatMock } from './ChatMock'
import styles from './CallDemo.module.css'

type MockModule = typeof import('@/features/call/mock')
type MockController = InstanceType<MockModule['MockCallController']>

interface Scene {
  scenarioId: string
  controller: MockController
  incoming: IncomingCallController
}

const ROLE_OPTIONS: { value: 'member' | 'guest'; label: string }[] = [
  { value: 'member', label: 'Участник' },
  { value: 'guest', label: 'Гость' },
]

/**
 * Витрина экранов звонка /__ui/call — только в разработке. Подставной контроллер и
 * сценарии загружаются динамическим импортом: в прод-сборку они не попадают.
 */
export function CallDemoPage() {
  const [mock, setMock] = useState<MockModule | null>(null)
  const [scenarioId, setScenarioId] = useState<string | null>(null)
  const [scene, setScene] = useState<Scene | null>(null)
  // «Сначала»: тот же сценарий заново
  const [run, setRun] = useState(0)

  useEffect(() => {
    let alive = true
    void import('@/features/call/mock').then((module) => {
      if (!alive) return
      setMock(module)
      setScenarioId((id) => id ?? module.DEFAULT_SCENARIO_ID)
    })
    return () => {
      alive = false
    }
  }, [])

  // Новый сценарий — новый контроллер, состояние интерфейса из сценария
  useEffect(() => {
    if (!mock || !scenarioId) return
    const scenario = mock.SCENARIOS.find((s) => s.id === scenarioId) ?? mock.SCENARIOS[0]!
    const controller = new mock.MockCallController(scenario.create(), scenario.options)
    const incoming = new mock.MockIncomingCallController(scenario.incoming ?? null, (result) => {
      toast.show({ text: result === 'accepted' ? 'Вызов принят' : 'Вызов отклонён' })
      if (result === 'accepted') {
        setScenarioId('direct')
        setRun((n) => n + 1)
      }
    })

    const ui = useCallUi.getState()
    ui.reset()
    useCallUi.setState({
      collapsed: scenario.ui?.collapsed ?? false,
      panel: scenario.ui?.panel ?? null,
      deviceMenuOpen: scenario.ui?.deviceMenuOpen ?? false,
      guestLinkOpen: scenario.ui?.guestLinkOpen ?? false,
      chatSeenId: scenario.ui?.chatSeen
        ? chatSeenMarker(controller.getSnapshot().chat.messages)
        : null,
    })

    const screen = scenario.screenFrom
      ? mock.createFakeScreen(`Экран: ${scenario.screenFrom}`)
      : null
    if (screen) controller.setScreenStream(screen.stream)

    const timer = window.setTimeout(() => {
      if (scenario.start === 'mic_device_lost') controller.simulateMicDeviceLost()
      if (scenario.start === 'peer_lost') controller.simulatePeerLost()
    }, 400)

    // Контроллер — внешний объект с таймерами: создаётся и разбирается вместе с эффектом
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setScene({ scenarioId: scenario.id, controller, incoming })
    return () => {
      window.clearTimeout(timer)
      controller.dispose()
      screen?.stop()
    }
  }, [mock, scenarioId, run])

  if (!mock || !scene) {
    return (
      <div className={styles.loading} role="status">
        <Spinner size={32} label="Загрузка витрины звонка" />
      </div>
    )
  }

  const scenario = mock.SCENARIOS.find((s) => s.id === scene.scenarioId)!

  return (
    <CallProvider controller={scene.controller} incoming={scene.incoming}>
      {scenario.role === 'guest' ? (
        <GuestCallPage key={`${scene.scenarioId}-${run}`} />
      ) : (
        <>
          {/* Как в каркасе: хост живёт всё время звонка, страница перемонтируется */}
          <CallHost key={`host-${scene.scenarioId}-${run}`} />
          <MemberScene key={`${scene.scenarioId}-${run}`} />
        </>
      )}
      <DevPanel
        mock={mock}
        scenarioId={scene.scenarioId}
        role={scenario.role}
        controller={scene.controller}
        onScenario={setScenarioId}
        onRestart={() => setRun((n) => n + 1)}
      />
    </CallProvider>
  )
}

/** Участник: каркас приложения, звонок в области переписки, свёрнутый звонок полосой. */
function MemberScene() {
  const phase = useCallSnapshot((s) => s.phase)
  const endReason = useCallSnapshot((s) => s.endReason)
  const chatId = useCallSnapshot((s) => s.chatId)
  const collapsed = useCallUi((s) => s.collapsed)
  const lowHeight = useMediaQuery(LOW_HEIGHT_QUERY)
  const [closed, setClosed] = useState(false)

  const target = useMemo(() => ({ chatId: chatId ?? 20 }), [chatId])
  const inCall = isStagePhase(phase)
  const showStage =
    (inCall && !collapsed) || (phase === 'ended' && endReason !== 'room_full' && !closed)
  const page = <CallPage target={target} onClose={() => setClosed(true)} />

  // Низкий экран: звонок занимает всё окно, список чатов скрыт (DESIGN.md §1.4)
  if (showStage && lowHeight) {
    return (
      <div className={styles.fullWindow}>
        {page}
        <IncomingCallCard inCall={inCall} />
      </div>
    )
  }

  return (
    <>
      <AppShell
        list={<ChatListMock />}
        mobileView="content"
        callBar={inCall && collapsed ? <CollapsedCallBar /> : undefined}
        callStage={showStage ? page : undefined}
      >
        <ChatMock />
        {!showStage && page}
      </AppShell>
      <IncomingCallCard inCall={inCall} />
    </>
  )
}

interface DevPanelProps {
  mock: MockModule
  scenarioId: string
  role: 'member' | 'guest'
  controller: MockController
  onScenario: (id: string) => void
  onRestart: () => void
}

function DevPanel({ mock, scenarioId, role, controller, onScenario, onRestart }: DevPanelProps) {
  const { preference, setPreference } = useTheme()
  const groups = [...new Set(mock.SCENARIOS.filter((s) => s.role === role).map((s) => s.group))]

  const switchRole = (next: 'member' | 'guest') => {
    const first = mock.SCENARIOS.find((s) => s.role === next)
    if (first && next !== role) onScenario(first.id)
  }

  return (
    <details className={styles.panel}>
      <summary className={styles.summary}>Витрина звонка</summary>
      <div className={styles.panelBody}>
        <label className={styles.field}>
          <span className={styles.fieldLabel}>Сценарий</span>
          <select
            className={styles.select}
            value={scenarioId}
            onChange={(event) => onScenario(event.target.value)}
          >
            {groups.map((group) => (
              <optgroup key={group} label={group}>
                {mock.SCENARIOS.filter((s) => s.role === role && s.group === group).map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.label}
                  </option>
                ))}
              </optgroup>
            ))}
          </select>
        </label>
        <Segmented
          ariaLabel="Роль"
          size="s"
          options={ROLE_OPTIONS}
          value={role}
          onChange={switchRole}
        />
        <Segmented
          ariaLabel="Тема оформления"
          size="s"
          options={THEME_OPTIONS}
          value={preference}
          onChange={setPreference}
        />
        <div className={styles.buttons}>
          <Button size="s" variant="secondary" onClick={onRestart}>
            Сначала
          </Button>
          <Button size="s" variant="secondary" onClick={() => controller.simulateGuestMessage()}>
            Сообщение в чат
          </Button>
          <Button size="s" variant="secondary" onClick={() => controller.simulatePeerLost()}>
            Обрыв участника
          </Button>
          <Button size="s" variant="secondary" onClick={() => controller.simulateOwnDrop()}>
            Свой обрыв
          </Button>
          <Button size="s" variant="secondary" onClick={() => controller.simulateMicDeviceLost()}>
            Микрофон отключился
          </Button>
        </div>
        <TextLink to="/__ui">К витрине компонентов</TextLink>
      </div>
    </details>
  )
}
