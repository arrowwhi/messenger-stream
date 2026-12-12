// Подставные зависимости модели гостя для тестов (без сети, WebSocket и sessionStorage).

import { vi, type Mock } from 'vitest'
import type { CallActions, CallEndReason, CallPhase, CallSnapshot } from '@/features/call/model'
import type { WsStatus } from '@/ws'
import { guestCallSnapshot } from '../controller'
import type { GuestCallInput, GuestFlowDeps, GuestWs } from './guestFlow'
import { createGuestSessionStorage } from './storage'
import type { GuestCallController, GuestLinkPreview, GuestSession } from './types'

export const PREVIEW: GuestLinkPreview = {
  chat_title: 'Поход на выходных',
  count: 3,
  capacity: 5,
  participants: [
    { peer_id: 'peer-anna', user_id: 1, name: 'Анна Смирнова', is_guest: false },
    { peer_id: 'peer-oleg', user_id: 2, name: 'Олег Ким', is_guest: false },
    { peer_id: 'peer-masha', user_id: 3, name: 'Маша Петрова', is_guest: false },
  ],
}

export const SESSION: GuestSession = {
  guest_token: 'test-guest-token',
  call_id: '7b6f1e2a-1c55-4d0e-8a7a-0f2b8f6b2c10',
  peer: {
    peer_id: 'peer-katya',
    user_id: null,
    is_guest: true,
    name: 'Катя',
    muted: false,
    mic_available: true,
    reconnecting: false,
    joined_at: '2026-12-11T15:05:00Z',
  },
}

export type FakeWs = GuestWs & {
  connectGuest: Mock<(token: string) => void>
  disconnect: Mock<() => void>
  setStatus(status: WsStatus): void
  emitCallEnded(callId: string): void
  emitPeerLeft(callId: string, peerId: string, reason?: string): void
}

/** Клиент WebSocket: статус меняет тест, `connectGuest` переводит в connecting. */
export function fakeWs(): FakeWs {
  let status: WsStatus = { kind: 'idle' }
  const statusListeners = new Set<(s: WsStatus) => void>()
  const endedListeners = new Set<(p: { call_id: string }) => void>()
  const leftListeners = new Set<(p: { call_id: string; peer_id: string; reason: string }) => void>()
  const setStatus = (next: WsStatus) => {
    status = next
    statusListeners.forEach((l) => l(next))
  }
  return {
    connectGuest: vi.fn<(token: string) => void>(() => setStatus({ kind: 'connecting' })),
    disconnect: vi.fn<() => void>(() => setStatus({ kind: 'idle' })),
    status: () => status,
    subscribeStatus: (handler) => {
      statusListeners.add(handler)
      return () => statusListeners.delete(handler)
    },
    onCallEnded: (handler) => {
      endedListeners.add(handler)
      return () => endedListeners.delete(handler)
    },
    onPeerLeft: (handler) => {
      leftListeners.add(handler)
      return () => leftListeners.delete(handler)
    },
    setStatus,
    emitCallEnded: (callId) => endedListeners.forEach((l) => l({ call_id: callId })),
    emitPeerLeft: (callId, peerId, reason = 'left') =>
      leftListeners.forEach((l) => l({ call_id: callId, peer_id: peerId, reason })),
  }
}

export type FakeController = GuestCallController & {
  setPhase(phase: CallPhase, endReason?: CallEndReason | null): void
  join: Mock<CallActions['join']>
  dispose: Mock<() => void>
}

/** Контроллер со снимком гостя; `join` переводит в preparing, фазы меняет тест. */
export function fakeController(input: GuestCallInput): FakeController {
  let snapshot: CallSnapshot = guestCallSnapshot(input)
  const listeners = new Set<() => void>()
  const setPhase = (phase: CallPhase, endReason: CallEndReason | null = null) => {
    snapshot = { ...snapshot, phase, endReason }
    listeners.forEach((l) => l())
  }
  const join = vi.fn<CallActions['join']>(() => setPhase('preparing'))
  const noop = () => undefined
  return {
    getSnapshot: () => snapshot,
    subscribe: (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    onEvent: () => noop,
    actions: {
      join,
      leave: () => setPhase('ended', 'left'),
      retry: noop,
      toggleMic: noop,
      retryMicPermission: noop,
      selectMic: noop,
      selectSpeaker: noop,
      startScreenShare: noop,
      stopScreenShare: noop,
      sendChatMessage: noop,
      createGuestLink: noop,
      revokeGuestLink: noop,
      resumeAudio: noop,
      invite: noop,
      cancelInvite: noop,
    },
    setPhase,
    join,
    dispose: vi.fn<() => void>(),
  }
}

export interface FakeDeps extends GuestFlowDeps {
  ws: FakeWs
  preview: Mock<GuestFlowDeps['preview']>
  createSession: Mock<GuestFlowDeps['createSession']>
  controllers: FakeController[]
  memory: Map<string, string>
}

/** Зависимости модели: превью и сессия успешны, хранилище — Map в памяти. */
export function fakeDeps(): FakeDeps {
  const memory = new Map<string, string>()
  const controllers: FakeController[] = []
  return {
    preview: vi.fn<GuestFlowDeps['preview']>(async () => PREVIEW),
    createSession: vi.fn<GuestFlowDeps['createSession']>(async (_token, name) => ({
      ...SESSION,
      peer: { ...SESSION.peer, name },
    })),
    ws: fakeWs(),
    storage: createGuestSessionStorage({
      getItem: (k) => memory.get(k) ?? null,
      setItem: (k, v) => void memory.set(k, v),
      removeItem: (k) => void memory.delete(k),
    }),
    createController: async (input) => {
      const controller = fakeController(input)
      controllers.push(controller)
      return controller
    },
    controllers,
    memory,
  }
}

/** Дождаться обработки обещаний (ответы подставных запросов). */
export async function flush(): Promise<void> {
  for (let i = 0; i < 5; i++) await Promise.resolve()
}
