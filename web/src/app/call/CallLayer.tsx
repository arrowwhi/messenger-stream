// Слой звонка пользователя (только при VITE_CALLS_ENABLED=1, отдельный чанк): движок и
// адаптер на сессию и CallProvider; экраны — в CallSurface. Слоты отдаются каркасу через
// мост features/call-entry (см. CallShell).

import { useEffect, useState } from 'react'
import { api } from '@/api'
import { getChat, chatTitle, useChatsStore } from '@/entities/chat'
import { bufferedRinging, forgetRinging, resetCallEntry } from '@/features/call-entry'
import {
  createCallController,
  gateSignaling,
  type CallControllerHandle,
} from '@/features/call/engine'
import { CallProvider, useCallUi } from '@/features/call/model'
import { createCallEngine, type CallEngine } from '@/rtc'
import { callChannel } from '@/ws'
import { CallSurface } from './CallSurface'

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
    // Движку — канал с фильтром: call.state отменённых вызовов до него не доходит.
    const gate = gateSignaling(callChannel)
    const engine = createCallEngine({ signaling: gate.signaling })
    const controller = createCallController({
      engine,
      channel: callChannel,
      guestLinks: api.calls.guestLink,
      resolveChat,
      subscribeChats,
      initialRinging: bufferedRinging(),
      onRingAnswered: forgetRinging,
      signalingGate: gate,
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
