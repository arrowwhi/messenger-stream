// Слой звонка пользователя (только при VITE_CALLS_ENABLED=1, отдельный чанк): движок и
// адаптер на сессию, CallProvider, экраны звонка в слотах каркаса, CallHost и карточка
// входящего вызова поверх любого экрана. Слоты отдаются каркасу через мост
// features/call-entry (см. CallShell).

import { useCallback, useEffect, useLayoutEffect, useMemo, useState } from 'react'
import { api } from '@/api'
import { getChat, chatTitle, useChatsStore } from '@/entities/chat'
import { bufferedRinging, resetCallEntry, useCallEntry } from '@/features/call-entry'
import { createCallController, type CallControllerHandle } from '@/features/call/engine'
import {
  CallProvider,
  isStagePhase,
  useCallActions,
  useCallSnapshot,
  useCallUi,
  useIncomingCall,
} from '@/features/call/model'
import { CallPage } from '@/pages/call'
import { createCallEngine, type CallEngine } from '@/rtc'
import { CallHost, CollapsedCallBar, IncomingCallCard, isInviteOutcome } from '@/widgets/call'
import { callChannel } from '@/ws'

interface Session {
  engine: CallEngine
  controller: CallControllerHandle
}

function resolveChat(chatId: number) {
  const chat = getChat(chatId)
  return chat ? { title: chatTitle(chat), kind: chat.type } : null
}

function subscribeChats(listener: () => void): () => void {
  return useChatsStore.subscribe(listener)
}

/** Движок и адаптер живут, пока смонтирован каркас вошедшего пользователя (сессия). */
export function CallLayer() {
  const [session, setSession] = useState<Session | null>(null)

  useEffect(() => {
    const engine = createCallEngine({ signaling: callChannel })
    const controller = createCallController({
      engine,
      channel: callChannel,
      guestLinks: api.calls.guestLink,
      resolveChat,
      subscribeChats,
      initialRinging: bufferedRinging(),
    })
    // Движок и адаптер — внешние объекты с подписками: создаются и разбираются вместе с
    // эффектом (в StrictMode — дважды), поэтому состояние выставляется здесь.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setSession({ engine, controller })
    return () => {
      controller.dispose()
      engine.dispose()
      resetCallEntry()
      useCallUi.getState().reset()
    }
  }, [])

  if (!session) return null
  return (
    <CallProvider controller={session.controller} incoming={session.controller.incoming}>
      <CallSurface controller={session.controller} />
    </CallProvider>
  )
}

function CallSurface({ controller }: { controller: CallControllerHandle }) {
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
      {/* Вне слота страница рисует только окна входа (E8) и «Комната заполнена» (E7) */}
      {!showStage && <CallPage target={target} onClose={closeOutcome} />}
      <IncomingCallCard inCall={inCall} />
    </>
  )
}
