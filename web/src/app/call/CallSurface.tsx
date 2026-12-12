import { useCallback, useLayoutEffect, useMemo, useState } from 'react'
import { useCallEntry } from '@/features/call-entry'
import { useRingtone } from '@/features/call-ringtone'
import {
  CallProvider,
  isStagePhase,
  useCallActions,
  useCallSnapshot,
  useCallUi,
  useIncomingCall,
  type CallController,
  type IncomingCallController,
} from '@/features/call/model'
import { CallDialogs, CallPage } from '@/pages/call'
import { CallHost, CollapsedCallBar, IncomingCallCard, isInviteOutcome } from '@/widgets/call'

/** Что нужно поверхности от адаптера: снимок, действия и входящие. */
export type CallSurfaceController = CallController & {
  readonly incoming: IncomingCallController | null
}

/**
 * Экраны звонка вошедшего пользователя: страница звонка в слоте `callStage` (разговор,
 * исходящий вызов и его итог D1), свёрнутая полоса в слоте `callBar`, а вне каркаса — только
 * CallHost, модальные окна (E7, E8) и карточка входящего. Слоты отдаются через мост
 * features/call-entry; итог «завершён / вышли» — тостом CallHost, не страницей.
 */
export function CallSurface({ controller }: { controller: CallSurfaceController }) {
  const phase = useCallSnapshot((s) => s.phase)
  const endReason = useCallSnapshot((s) => s.endReason)
  const chatId = useCallSnapshot((s) => s.chatId)
  const collapsed = useCallUi((s) => s.collapsed)
  const incoming = useIncomingCall()
  const actions = useCallActions()

  // Итог личного вызова (D1) — карточка в области переписки, пока её не закрыли.
  // Пересчёт при смене фазы — прямо в рендере (без эффекта и лишнего кадра).
  const [outcomeOpen, setOutcomeOpen] = useState(false)
  const [seenPhase, setSeenPhase] = useState(phase)
  if (seenPhase !== phase) {
    setSeenPhase(phase)
    setOutcomeOpen(phase === 'ended' && isInviteOutcome(endReason))
  }

  const inCall = isStagePhase(phase) || phase === 'ringing'
  // Рингтон — только в ведущей вкладке по звуку; карточка входящего видна во всех. Уже в
  // звонке — один короткий сигнал вместо цикла.
  useRingtone(incoming, { inCall })
  const showStage = (inCall && !collapsed) || (phase === 'ended' && outcomeOpen)
  const showBar = isStagePhase(phase) && collapsed
  const busy = phase !== 'idle' && phase !== 'ended'

  const closeOutcome = useCallback(() => setOutcomeOpen(false), [])
  const target = useMemo(() => ({ chatId: chatId ?? 0 }), [chatId])

  // Элементы слотов — со своим CallProvider: каркас рендерит их вне этого дерева.
  const stage = useMemo(
    () =>
      showStage ? (
        <CallProvider controller={controller} incoming={controller.incoming}>
          <CallPage target={target} onClose={closeOutcome} />
        </CallProvider>
      ) : null,
    [showStage, controller, target, closeOutcome],
  )
  const bar = useMemo(
    () =>
      showBar ? (
        <CallProvider controller={controller} incoming={controller.incoming}>
          <CollapsedCallBar />
        </CallProvider>
      ) : null,
    [showBar, controller],
  )

  const start = useCallback(
    (id: number, kind: 'direct' | 'group') => {
      if (kind === 'group') actions.join({ chatId: id })
      else actions.invite(id)
    },
    [actions],
  )
  const expand = useCallback(() => useCallUi.getState().setCollapsed(false), [])

  useLayoutEffect(() => {
    useCallEntry.setState({
      ready: true,
      chatId: busy ? chatId : null,
      busy,
      start,
      expand,
      stage,
      bar,
      focus: showStage || incoming !== null,
    })
  }, [busy, chatId, start, expand, stage, bar, showStage, incoming])

  return (
    <>
      <CallHost />
      {/* Вне каркаса — только модальные окна: вход без микрофона (E8), комната заполнена (E7) */}
      {!showStage && <CallDialogs target={target} onClose={closeOutcome} />}
      <IncomingCallCard inCall={inCall} />
    </>
  )
}
