// Состояние звонка: zustand vanilla (движок пишет вне React) + хук для экранов.

import { useStore } from 'zustand'
import { createStore, type StoreApi } from 'zustand/vanilla'
import type { CallEndReason as ServerEndReason, CallKind } from '@/api/generated/ws'
import type { DeviceOption, MicStatus } from './media'
import type { Quality } from './speaking'

export type CallPhase =
  'idle' | 'preparing' | 'joining' | 'active' | 'reconnecting' | 'failed' | 'ended'

export type EndReason = 'left' | 'ended' | 'room_full' | 'replaced' | 'kicked' | 'error'

export type PeerConnectionState = 'connecting' | 'connected' | 'reconnecting' | 'failed'

export interface Participant {
  peerId: string
  userId: number | null
  name: string
  isGuest: boolean
  isSelf: boolean
  muted: boolean
  micAvailable: boolean
  speaking: boolean
  /** Для себя всегда `connected`. */
  connection: PeerConnectionState
  quality: Quality
  /** Звук участника (у себя — null; свой поток в `mic.stream`). */
  audioStream: MediaStream | null
  joinedAt: string
}

export interface CallError {
  code: string
  message: string
}

export interface CallStoreState {
  phase: CallPhase
  endReason: EndReason | null
  /** Сырая причина из `call.ended` (`ended`, `hangup`, `declined`…), если звонок закончил сервер. */
  serverEndReason: ServerEndReason | null
  durationSec: number | null
  callId: string | null
  kind: CallKind | null
  startedAt: string | null
  capacity: number
  selfPeerId: string | null
  isGuest: boolean
  /** По `joinedAt`, включая себя. */
  participants: Participant[]
  mic: {
    status: MicStatus
    muted: boolean
    devices: DeviceOption[]
    selectedId: string | null
    stream: MediaStream | null
  }
  output: { supported: boolean; devices: DeviceOption[]; selectedId: string | null }
  screen: {
    sharerPeerId: string | null
    /** У показывающего — свой поток (предпросмотр); у остальных — видео от показывающего. */
    stream: MediaStream | null
    canShareScreen: boolean
  }
  audioBlocked: boolean
  /** Последняя ошибка (сбрасывается при новом входе). */
  error: CallError | null
}

export type CallStore = StoreApi<CallStoreState>

export function initialCallState(): CallStoreState {
  return {
    phase: 'idle',
    endReason: null,
    serverEndReason: null,
    durationSec: null,
    callId: null,
    kind: null,
    startedAt: null,
    capacity: 5,
    selfPeerId: null,
    isGuest: false,
    participants: [],
    mic: { status: 'idle', muted: false, devices: [], selectedId: null, stream: null },
    output: { supported: false, devices: [], selectedId: null },
    screen: { sharerPeerId: null, stream: null, canShareScreen: false },
    audioBlocked: false,
    error: null,
  }
}

export function createCallStore(): CallStore {
  return createStore<CallStoreState>()(() => initialCallState())
}

/** Хук для экранов: `useCallStore(engine.store, (s) => s.phase)`. */
export function useCallStore<T>(store: CallStore, selector: (s: CallStoreState) => T): T {
  return useStore(store, selector)
}

/** Сортировка участников по времени входа (стабильно по `peerId` при равенстве). */
export function sortParticipants(list: Participant[]): Participant[] {
  return [...list].sort((a, b) =>
    a.joinedAt === b.joinedAt ? (a.peerId < b.peerId ? -1 : 1) : a.joinedAt < b.joinedAt ? -1 : 1,
  )
}
