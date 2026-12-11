// Подставной контроллер звонка для витрины /__ui/call и тестов: без WebRTC, WS и REST.
// Действия меняют снимок с небольшой задержкой, как настоящий движок. В прод-сборку
// не попадает: импортируется только динамически со страницы витрины.

import type {
  CallActions,
  CallChatMessageView,
  CallController,
  CallEvent,
  CallParticipantView,
  CallSnapshot,
} from '../model/types'

export interface MockCallOptions {
  /** «Говорит» переходит от участника к участнику по таймеру. */
  animateSpeaking?: boolean
  /** Чем закончится запрос микрофона (вход и «Проверить ещё раз»). */
  micOutcome?: 'grant' | 'deny' | 'missing'
  /** Задержка ответов «сервера», мс. */
  latency?: number
}

const SPEAKING_INTERVAL_MS = 1600

let clientSeq = 0

export class MockCallController implements CallController {
  private snapshot: CallSnapshot
  private readonly listeners = new Set<() => void>()
  private readonly eventListeners = new Set<(event: CallEvent) => void>()
  private readonly timers = new Set<ReturnType<typeof setTimeout>>()
  private speakingTimer: ReturnType<typeof setInterval> | null = null
  private readonly options: Required<MockCallOptions>

  constructor(initial: CallSnapshot, options: MockCallOptions = {}) {
    this.snapshot = initial
    this.options = {
      animateSpeaking: options.animateSpeaking ?? false,
      micOutcome: options.micOutcome ?? 'grant',
      latency: options.latency ?? 600,
    }
    if (this.options.animateSpeaking) this.startSpeaking()
  }

  getSnapshot = (): CallSnapshot => this.snapshot

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  onEvent = (listener: (event: CallEvent) => void): (() => void) => {
    this.eventListeners.add(listener)
    return () => this.eventListeners.delete(listener)
  }

  /** Останавливает таймеры; после этого контроллер не меняется. */
  dispose(): void {
    this.timers.forEach((timer) => clearTimeout(timer))
    this.timers.clear()
    if (this.speakingTimer) clearInterval(this.speakingTimer)
    this.speakingTimer = null
  }

  // --- Помощники витрины: события «со стороны сервера» ---

  /** Поток экрана, который «пришёл» от показывающего (у зрителя). */
  setScreenStream(stream: MediaStream | null): void {
    this.set((s) => ({ screen: { ...s.screen, stream } }))
  }

  /** Сообщение от гостя в чат звонка (для бейджа непрочитанных). */
  simulateGuestMessage(text = 'А меня слышно?'): void {
    const guest = this.snapshot.participants.find((p) => p.isGuest && !p.isSelf)
    const author = guest ?? this.snapshot.participants.find((p) => !p.isSelf)
    if (!author) return
    this.pushMessage({
      id: `srv-${++clientSeq}`,
      kind: 'text',
      event: null,
      peerId: author.peerId,
      name: author.name,
      isGuest: author.isGuest,
      isSelf: false,
      text,
      sentAt: new Date().toISOString(),
      status: 'sent',
    })
  }

  /** Обрыв участника: «Переподключается…», затем «Игорь отключился» (E9). */
  simulatePeerLost(): void {
    const peer = this.snapshot.participants.filter((p) => !p.isSelf).at(-1)
    if (!peer) return
    this.updateParticipant(peer.peerId, { connection: 'reconnecting', speaking: false })
    this.later(() => {
      this.set((s) => ({
        participants: s.participants.filter((p) => p.peerId !== peer.peerId),
        screen:
          s.screen.sharerPeerId === peer.peerId ? { sharerPeerId: null, stream: null } : s.screen,
      }))
      this.emit({ type: 'peer_lost', peerName: peer.name })
    }, 2500)
  }

  /** Микрофон выдернули: E3 «Микрофон отключён. Выберите другое устройство». */
  simulateMicDeviceLost(): void {
    this.set((s) => ({
      mic: {
        ...s.mic,
        devices: s.mic.devices.filter((d) => d.id !== s.mic.selectedId),
        selectedId: null,
      },
    }))
    this.emit({ type: 'mic_device_lost' })
  }

  /** Свой обрыв связи: reconnecting, затем снова active. */
  simulateOwnDrop(): void {
    this.set({ phase: 'reconnecting' })
    this.later(() => this.set({ phase: 'active' }), 3000)
  }

  // --- Действия ---

  actions: CallActions = {
    join: (target, opts) => {
      const { phase, mic } = this.snapshot
      if (phase === 'active' || phase === 'joining') return
      if (opts?.withoutMic) {
        this.set({ mic: { ...mic, status: 'off', stream: null } })
        this.updateSelf({ muted: true, micAvailable: false })
        this.enter()
        return
      }
      this.set({
        phase: 'preparing',
        endReason: null,
        chatId: 'chatId' in target ? target.chatId : this.snapshot.chatId,
        mic: { ...mic, status: 'pending' },
      })
      this.later(() => this.resolveMic(true), this.options.latency * 2)
    },

    leave: () => {
      // «Отмена» на экране входа: звонка ещё не было
      if (this.snapshot.phase === 'preparing') {
        this.set({ phase: 'idle', endReason: null })
        return
      }
      if (this.snapshot.self.peerId === this.snapshot.screen.sharerPeerId) {
        this.set({ screen: { sharerPeerId: null, stream: null } })
      }
      this.set({ phase: 'ended', endReason: 'left' })
    },

    retry: () => {
      if (this.snapshot.phase !== 'failed') return
      this.set({ phase: 'reconnecting' })
      this.later(() => this.set({ phase: 'active' }), this.options.latency * 2)
    },

    toggleMic: () => {
      const { status } = this.snapshot.mic
      if (status !== 'on' && status !== 'muted') return
      const muted = status === 'on'
      this.set((s) => ({ mic: { ...s.mic, status: muted ? 'muted' : 'on' } }))
      this.updateSelf({ muted, ...(muted ? { speaking: false } : {}) })
    },

    retryMicPermission: () => {
      const inCall = this.snapshot.phase !== 'preparing'
      this.set((s) => ({ mic: { ...s.mic, status: 'pending' } }))
      this.later(() => this.resolveMic(!inCall), this.options.latency * 2)
    },

    selectMic: (deviceId) => this.set((s) => ({ mic: { ...s.mic, selectedId: deviceId } })),

    selectSpeaker: (deviceId) =>
      this.set((s) => ({ speaker: { ...s.speaker, selectedId: deviceId } })),

    startScreenShare: () => {
      const { screen, self, participants } = this.snapshot
      if (!self.canShareScreen) return
      if (screen.sharerPeerId && screen.sharerPeerId !== self.peerId) {
        const sharer = participants.find((p) => p.peerId === screen.sharerPeerId)
        this.emit({ type: 'screen_busy', peerName: sharer?.name })
        return
      }
      this.set({ screen: { sharerPeerId: self.peerId, stream: null } })
      this.updateSelf({ sharingScreen: true })
    },

    stopScreenShare: () => {
      if (this.snapshot.screen.sharerPeerId !== this.snapshot.self.peerId) return
      this.set({ screen: { sharerPeerId: null, stream: null } })
      this.updateSelf({ sharingScreen: false })
    },

    sendChatMessage: (text) => {
      const self = this.snapshot.participants.find((p) => p.isSelf)
      const trimmed = text.trim()
      if (!self || trimmed === '') return
      const id = `client-${++clientSeq}`
      this.pushMessage({
        id,
        kind: 'text',
        event: null,
        peerId: self.peerId,
        name: self.name,
        isGuest: self.isGuest,
        isSelf: true,
        text: trimmed,
        sentAt: new Date().toISOString(),
        status: 'sending',
      })
      // Слово «ошибка» в тексте — способ показать неотправленное сообщение на витрине
      const failed = /ошибка/i.test(trimmed)
      this.later(() => {
        this.set((s) => ({
          chat: {
            messages: s.chat.messages.map((m) =>
              m.id === id ? { ...m, status: failed ? 'failed' : 'sent' } : m,
            ),
          },
        }))
      }, this.options.latency)
    },

    createGuestLink: () => {
      if (this.snapshot.guestLinkBusy || this.snapshot.guestLink) return
      this.set({ guestLinkBusy: true })
      this.later(() => {
        this.set({
          guestLinkBusy: false,
          guestLink: { url: `${location.origin}/g/k2v9-xq7p-m3t8-hike` },
        })
      }, this.options.latency)
    },

    revokeGuestLink: () => {
      if (this.snapshot.guestLinkBusy || !this.snapshot.guestLink) return
      this.set({ guestLinkBusy: true })
      this.later(() => {
        this.set({ guestLinkBusy: false, guestLink: null })
        this.emit({ type: 'guest_link_revoked' })
      }, this.options.latency)
    },

    resumeAudio: () => this.set({ audioBlocked: false }),

    invite: () => undefined,
    cancelInvite: () => undefined,
  }

  // --- Внутреннее ---

  private set(patch: Partial<CallSnapshot> | ((s: CallSnapshot) => Partial<CallSnapshot>)): void {
    const next = typeof patch === 'function' ? patch(this.snapshot) : patch
    this.snapshot = { ...this.snapshot, ...next }
    this.listeners.forEach((listener) => listener())
  }

  private emit(event: CallEvent): void {
    this.eventListeners.forEach((listener) => listener(event))
  }

  private later(fn: () => void, ms: number): void {
    const timer = setTimeout(() => {
      this.timers.delete(timer)
      fn()
    }, ms)
    this.timers.add(timer)
  }

  private updateParticipant(peerId: string, patch: Partial<CallParticipantView>): void {
    this.set((s) => ({
      participants: s.participants.map((p) => (p.peerId === peerId ? { ...p, ...patch } : p)),
    }))
  }

  private updateSelf(patch: Partial<CallParticipantView>): void {
    const selfId = this.snapshot.self.peerId
    if (selfId) this.updateParticipant(selfId, patch)
  }

  private pushMessage(message: CallChatMessageView): void {
    this.set((s) => ({ chat: { messages: [...s.chat.messages, message].slice(-200) } }))
  }

  /** Итог запроса микрофона; enterAfter — войти в звонок после выдачи разрешения. */
  private resolveMic(enterAfter: boolean): void {
    const outcome = this.options.micOutcome
    if (outcome !== 'grant') {
      this.set((s) => ({ mic: { ...s.mic, status: outcome === 'deny' ? 'denied' : 'missing' } }))
      return
    }
    this.set((s) => ({ mic: { ...s.mic, status: 'on' } }))
    this.updateSelf({ muted: false, micAvailable: true })
    if (enterAfter) this.enter()
  }

  private enter(): void {
    this.set({ phase: 'joining', endReason: null })
    this.later(() => {
      this.set((s) => ({ phase: 'active', startedAt: s.startedAt ?? new Date().toISOString() }))
    }, this.options.latency)
  }

  private startSpeaking(): void {
    let turn = 0
    this.speakingTimer = setInterval(() => {
      const { phase, participants } = this.snapshot
      if (phase !== 'active') return
      const candidates = participants.filter(
        (p) => !p.muted && p.micAvailable && p.connection === 'connected',
      )
      const speaker = candidates.length > 0 ? candidates[turn++ % candidates.length] : undefined
      this.set({
        participants: participants.map((p) =>
          p.speaking === (p === speaker) ? p : { ...p, speaking: p === speaker },
        ),
      })
    }, SPEAKING_INTERVAL_MS)
  }
}
