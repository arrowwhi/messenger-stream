// Движок звонка: комната, участники, mesh из PeerLink, медиа, «говорит», качество.
// Интерфейса нет — только хранилище (store.ts), действия и разовые события.

import type { CallPeer, CallState, SignalData, SignalKind } from '@/api/generated/ws'
import { api } from '@/api'
import { type GetIceServers, IceProvider } from './ice'
import {
  AudioPlayback,
  type MediaDevicesLike,
  type MicStatus,
  canShareScreen,
  defaultMediaDevices,
  listDevices,
  requestMic,
  requestScreen,
  supportsSinkId,
} from './media'
import { REPLACEMENT_HOLD_MS, ReplacementBook } from './negotiation'
import { type LinkCounters, PeerLink, newCounters } from './peerLink'
import { SignalQueue } from './signalQueue'
import { type SignalingChannel, isOpenStatus, listen, signalingErrorCode } from './signaling'
import {
  SpeakingDetector,
  type Quality,
  classifyQuality,
  lossPercent,
  receiverLevel,
} from './speaking'
import {
  type CallStore,
  type CallStoreState,
  type EndReason,
  type Participant,
  type PeerConnectionState,
  createCallStore,
  initialCallState,
  sortParticipants,
} from './store'

export type JoinTarget = { chatId: number } | { guest: true }

export interface JoinOptions {
  /** Войти «только слушать», не запрашивая микрофон. */
  withoutMic?: boolean
}

export type CallEngineEvent =
  | { type: 'peer_joined'; peerId: string; userId: number | null; name: string }
  | { type: 'peer_left'; peerId: string; userId: number | null; name: string }
  | { type: 'peer_lost'; peerId: string; userId: number | null; name: string }
  | { type: 'mic_device_lost' }
  | { type: 'screen_busy' }
  | { type: 'error'; code: string; message: string }

export interface CallEngineDeps {
  signaling: SignalingChannel
  /** По умолчанию `api.calls.iceServers()`; гостю передайте `() => api.calls.iceServers({ guestToken })`. */
  getIceServers?: GetIceServers
  /** По умолчанию `navigator.mediaDevices`; dev-страница подставляет синтетику. */
  mediaDevices?: MediaDevicesLike | null
  createPeerConnection?(cfg: RTCConfiguration): RTCPeerConnection
  /** Громкость воспроизведения собеседников (0..1), по умолчанию 1. */
  audioVolume?: number
  log?(msg: string): void
}

export interface CallEngineDebug {
  readonly counters: LinkCounters & {
    joins: number
    /** Сигналы, не доставленные серверу (обрыв, ошибка): восполняются новым offer. */
    signalsUnsent: number
    /** Повторы `call.signal` после `rate_limited`. */
    signalRetries: number
    /** Повторы исчерпаны: очередь адресата сброшена, ему отправлен новый offer. */
    signalGiveUps: number
    ticks: number
    tickMs: number
    statsMs: number
  }
  links(): {
    peerId: string
    state: PeerConnectionState
    signaling: RTCSignalingState
    ice: RTCIceConnectionState
    session: string | null
  }[]
  simulateIceFailure(peerId: string): void
  recreate(peerId: string): void
  /** Громкость воспроизведения собеседников (0..1). */
  setVolume(v: number): void
}

export interface CallEngine {
  readonly store: CallStore
  join(target: JoinTarget, opts?: JoinOptions): Promise<void>
  leave(): Promise<void>
  rejoin(): Promise<void>
  setMuted(muted: boolean): void
  retryMic(): Promise<void>
  setInputDevice(deviceId: string): Promise<void>
  setOutputDevice(deviceId: string): Promise<void>
  startScreenShare(): Promise<void>
  stopScreenShare(): void
  resumeAudio(): Promise<void>
  onEvent(fn: (e: CallEngineEvent) => void): () => void
  /** Отписаться от канала и всё закрыть (сменился пользователь, размонтирование приложения). */
  dispose(): void
  readonly debug: CallEngineDebug
}

/** Сведения об удалённом участнике: данные сервера + локальное. */
interface PeerInfo {
  peerId: string
  userId: number | null
  name: string
  isGuest: boolean
  muted: boolean
  micAvailable: boolean
  serverReconnecting: boolean
  joinedAt: string
  /** Ключ соединения в `links` (отличается от `peerId`, пока ждём переназначения). */
  linkKey: string
  speaking: boolean
  quality: Quality
  detector: SpeakingDetector
  /** Гость, который может оказаться тем же соединением после переподключения: не показываем до решения. */
  hidden: boolean
}

const TICK_MS = 200
const STATS_EVERY = 10 // каждые 2 с
const LEAVE_TIMEOUT_MS = 2_000
/**
 * Сколько ждать запоздалого ответа на `call.join`, отклонённый без кода (таймаут при живом
 * канале): пришедший за это время `call.state` считаем ответом на него, а не входом Ф11.
 */
const LOST_JOIN_WINDOW_MS = 10_000

/**
 * Отправленный движком `call.join`. Порядок ответов сервера не важен: `ack` и `call.state`
 * могут прийти в любом порядке (PROTOCOL.md описывает `ack` → `call.state`, а сервер шлёт
 * `call.state` раньше `ack`). `call.state` относится к самому раннему ещё не сопоставленному
 * входу в тот же звонок (ждущему ответа или с ack); поздний `ack` к уже сопоставленному
 * входу ничего не меняет. Вход «брошен», если с его отправки поколение сменилось.
 */
interface JoinRecord {
  gen: number
  /** Куда входили: `chat:<id>` или `guest` — тот же ли это звонок, что текущий вход. */
  key: string
  isRejoin: boolean
  /** `pending` — ждём ответ; `acked` — ack пришёл, ждём call.state; `lost` — отклонён без кода. */
  status: 'pending' | 'acked' | 'lost'
  /** `call.state` по этому входу уже пришёл (ack может прийти позже — его пропускаем). */
  matched: boolean
  callId: string | null
  lostAt: number
  /** call.leave по этому входу уже отправлен. */
  released: boolean
}

function targetKey(t: JoinTarget): string {
  return 'chatId' in t ? `chat:${t.chatId}` : 'guest'
}

/**
 * Может ли `call.state` быть ответом на этот `call.join`. С известным `call_id` (из ack) — только
 * тот же звонок. Иначе вход в чат — только `call.state` того же чата: звонок из другого чата
 * (личный вызов Ф11) — не наш. Гостевой вход — только `call.state`, где мы гость: гость не может
 * войти мимо движка (личные вызовы ему недоступны), а пользователь гостем не бывает.
 */
function joinMatches(rec: JoinRecord, st: CallState): boolean {
  if (rec.callId !== null) return rec.callId === st.call_id
  if (rec.key === 'guest') {
    return st.peers.find((p) => p.peer_id === st.self_peer_id)?.is_guest === true
  }
  return rec.key === `chat:${st.chat_id}`
}

export function createCallEngine(deps: CallEngineDeps): CallEngine {
  return new Engine(deps)
}

class Engine implements CallEngine {
  readonly store: CallStore
  readonly debug: CallEngineDebug

  private readonly sig: SignalingChannel
  private readonly md: MediaDevicesLike | null
  private readonly ice: IceProvider
  private readonly playback: AudioPlayback
  private readonly counters: CallEngineDebug['counters']
  private readonly listeners = new Set<(e: CallEngineEvent) => void>()
  private readonly unsubs: (() => void)[] = []
  private readonly signals: SignalQueue

  private target: JoinTarget | null = null
  /** Цель последнего входа — для `rejoin()` из `ended` (сам `target` обнуляется при завершении). */
  private lastTarget: JoinTarget | null = null
  /**
   * Поколение звонка: растёт при каждом сбросе (вход, выход, завершение). Асинхронные шаги
   * входа сверяют его после каждого `await` и молча прекращаются, если звонок уже другой.
   */
  private gen = 0
  /** Входы, на которые ещё ждём `call.state` (по порядку отправки). */
  private joins: JoinRecord[] = []
  /** `peer_id` мест брошенных входов: их `call.peer.left {replaced}` — не про наше место. */
  private abandonedPeerIds = new Set<string>()
  /** Повторный `call.screen.start` после повторного входа ещё не подтверждён. */
  private screenResuming = false
  private withoutMic = false
  private callId: string | null = null
  private selfPeerId: string | null = null
  private selfInfo: CallPeer | null = null
  private previousSelfIds = new Set<string>()
  private peers = new Map<string, PeerInfo>()
  private links = new Map<string, PeerLink>()
  private linkIds = new WeakMap<PeerLink, string>()
  private nextLinkId = 1
  private replacements = new ReplacementBook()
  private replacementTimers = new Map<string, ReturnType<typeof setTimeout>>()
  private leaving = false
  private joinInFlight = false
  /** Повторный вход отправлен, `call.state` ещё не пришёл: `replaced` со своим id — наш же. */
  private rejoinPending = false
  /**
   * Текущий звонок — неотвеченный личный вызов (`call.state {ringing}` у звонящего). Его нет в
   * `ready.calls` (PROTOCOL.md §2, §4): после обрыва в него возвращаются тем же `call.join`.
   */
  private unanswered = false

  private micStream: MediaStream | null = null
  private micTrack: MediaStreamTrack | null = null
  private selfDetector = new SpeakingDetector()
  private selfLevel: number | null = null
  private screenTrack: MediaStreamTrack | null = null
  private screenStream: MediaStream | null = null
  private remoteScreen = new WeakMap<MediaStreamTrack, MediaStream>()

  private timer: ReturnType<typeof setInterval> | null = null
  private tickNo = 0
  private onDeviceChange = () => void this.handleDeviceChange()

  constructor(private readonly deps: CallEngineDeps) {
    this.store = createCallStore()
    this.sig = deps.signaling
    this.md = deps.mediaDevices === undefined ? defaultMediaDevices() : deps.mediaDevices
    this.ice = new IceProvider(deps.getIceServers ?? (() => api.calls.iceServers()))
    this.playback = new AudioPlayback((b) => this.patch({ audioBlocked: b }), deps.audioVolume ?? 1)
    this.counters = {
      ...newCounters(),
      joins: 0,
      signalsUnsent: 0,
      signalRetries: 0,
      signalGiveUps: 0,
      ticks: 0,
      tickMs: 0,
      statsMs: 0,
    }
    this.signals = new SignalQueue({
      send: (sg) =>
        this.sig.request('call.signal', {
          call_id: sg.callId,
          to_peer_id: sg.to,
          kind: sg.kind,
          data: sg.data,
        }),
      onRetry: () => this.counters.signalRetries++,
      // Не дошло (обрыв, ошибка): после возврата канала движок входит заново и шлёт новый
      // offer по каждому соединению — он и восполнит потерянные описания и кандидаты.
      onDropped: (sg, code) => {
        this.counters.signalsUnsent++
        this.log(`signal ${sg.kind} to ${sg.to} not delivered: ${code ?? 'no connection'}`)
      },
      // Адресат так и не принял сигнал: что-то из согласования потеряно — предлагаем заново.
      onGiveUp: (to) => {
        this.counters.signalGiveUps++
        this.links.get(to)?.reoffer()
      },
      log: (m) => this.log(m),
    })
    this.store.setState({ output: { supported: supportsSinkId(), devices: [], selectedId: null } })

    const s = this.sig
    this.unsubs.push(
      listen(s, 'call.state', (p) => void this.onState(p)),
      listen(s, 'call.peer.joined', (p) => this.onPeerJoined(p.call_id, p.peer)),
      listen(s, 'call.peer.updated', (p) => this.onPeerUpdated(p.call_id, p.peer)),
      listen(s, 'call.peer.left', (p) => this.onPeerLeft(p.call_id, p.peer_id, p.reason)),
      listen(s, 'call.screen', (p) => this.onScreen(p.call_id, p.peer_id)),
      listen(s, 'call.signal', (p) => this.onSignal(p.call_id, p.from_peer_id, p.kind, p.data)),
      listen(s, 'call.ended', (p) => this.onEnded(p.call_id, p.reason, p.duration_sec)),
      s.onReady((ready, info) =>
        this.onReady(
          info.recovered,
          ready.calls.map((c) => c.call_id),
        ),
      ),
      this.ice.onUpdate((servers) => {
        for (const l of this.links.values()) l.setIceServers(servers)
      }),
    )
    if (s.subscribeStatus)
      this.unsubs.push(
        s.subscribeStatus((st) => (isOpenStatus(st) ? undefined : this.onDisconnect())),
      )
    this.md?.addEventListener?.('devicechange', this.onDeviceChange)

    this.debug = {
      counters: this.counters,
      links: () =>
        [...this.links].map(([peerId, l]) => ({
          peerId,
          state: l.state,
          signaling: l.pc.signalingState,
          ice: l.pc.iceConnectionState,
          session: l.remoteSessionId,
        })),
      simulateIceFailure: (peerId) => this.linkOf(peerId)?.simulateFailure(),
      recreate: (peerId) => this.linkOf(peerId)?.recreate(),
      setVolume: (v) => this.playback.setVolume(v),
    }
  }

  // =================== действия ===================

  join(target: JoinTarget, opts: JoinOptions = {}): Promise<void> {
    const phase = this.state().phase
    if (phase !== 'idle' && phase !== 'ended' && phase !== 'failed') return Promise.resolve()
    this.resetCall()
    const gen = this.gen
    this.target = target
    this.lastTarget = target
    this.withoutMic = !!opts.withoutMic
    const isGuest = 'guest' in target
    this.store.setState({
      ...initialCallState(),
      phase: 'preparing',
      isGuest,
      output: this.state().output,
      mic: { ...this.state().mic, status: 'idle', muted: false, stream: null },
      screen: {
        sharerPeerId: null,
        stream: null,
        canShareScreen: canShareScreen(this.md, isGuest),
      },
    })
    this.ice.start()
    // Микрофон — синхронно, до любого await (жест пользователя в Safari).
    const mic = this.withoutMic ? Promise.resolve() : this.acquireMic(null)
    // Вышли, пока висел запрос микрофона, — не входим.
    return mic.then(() => (gen === this.gen ? this.sendJoin(false) : undefined))
  }

  async leave(): Promise<void> {
    const callId = this.callId
    const phase = this.state().phase
    if (phase === 'idle' || phase === 'ended') return
    this.leaving = true
    // call.join в пути: его ack и call.state придут уже после выхода — см. sendJoin и onState.
    const req = callId
      ? this.sig.request('call.leave', { call_id: callId }).then(
          () => undefined,
          () => undefined,
        )
      : Promise.resolve()
    this.end('left')
    await Promise.race([req, delay(LEAVE_TIMEOUT_MS)])
  }

  rejoin(): Promise<void> {
    const phase = this.state().phase
    if (phase === 'ended') {
      const t = this.lastTarget
      return t ? this.join(t, { withoutMic: this.withoutMic }) : Promise.resolve()
    }
    if (!this.target) return Promise.resolve()
    if (phase === 'failed' && this.selfInfo === null && this.links.size === 0 && !this.micTrack) {
      // Вход не состоялся с самого начала — начать заново (микрофон снова из жеста).
      this.store.setState({ phase: 'ended' })
      return this.join(this.target, { withoutMic: this.withoutMic })
    }
    if (phase === 'failed') {
      this.patch({ phase: 'reconnecting', error: null })
      return this.sendJoin(true)
    }
    return Promise.resolve()
  }

  setMuted(muted: boolean): void {
    if (this.micTrack) this.micTrack.enabled = !muted
    if (muted && this.selfDetector.reset()) this.refreshParticipants()
    this.patch({ mic: { ...this.state().mic, muted } })
    this.refreshParticipants()
    this.sendMedia()
  }

  retryMic(): Promise<void> {
    // Синхронно из жеста: getUserMedia вызывается внутри acquireMic без await.
    this.withoutMic = false
    return this.acquireMic(this.state().mic.selectedId).then(() => this.sendMedia())
  }

  setInputDevice(deviceId: string): Promise<void> {
    return this.acquireMic(deviceId).then(() => this.sendMedia())
  }

  async setOutputDevice(deviceId: string): Promise<void> {
    try {
      await this.playback.setSink(deviceId)
      this.patch({ output: { ...this.state().output, selectedId: deviceId } })
    } catch (e) {
      this.fail('output_device', 'Не удалось переключить устройство вывода звука', e)
    }
  }

  startScreenShare(): Promise<void> {
    const st = this.state()
    const callId = this.callId
    if (!st.screen.canShareScreen || !callId || this.screenTrack) return Promise.resolve()
    if (st.screen.sharerPeerId && st.screen.sharerPeerId !== this.selfPeerId) {
      this.emit({ type: 'screen_busy' })
      return Promise.resolve()
    }
    // Сначала браузер (синхронно из жеста — иначе Safari откажет), затем сервер.
    return requestScreen(this.md).then(
      async (stream) => {
        const track = stream.getVideoTracks()[0]
        if (!track) {
          stream.getTracks().forEach((t) => t.stop())
          return
        }
        try {
          track.contentHint = 'detail'
        } catch {
          // старые браузеры
        }
        try {
          await this.sig.request('call.screen.start', { call_id: callId })
        } catch (e) {
          stream.getTracks().forEach((t) => t.stop())
          const code = signalingErrorCode(e)
          if (code === 'screen_busy') this.emit({ type: 'screen_busy' })
          else this.fail(code ?? 'screen', 'Не удалось начать показ экрана', e)
          return
        }
        if (this.callId !== callId) {
          stream.getTracks().forEach((t) => t.stop())
          return
        }
        this.screenTrack = track
        this.screenStream = stream
        track.addEventListener('ended', () => {
          if (this.screenTrack === track) this.stopScreenShare()
        })
        for (const l of this.links.values()) l.setLocalTrack('video', track)
        this.applyLimits()
        this.patch({ screen: { ...this.state().screen, sharerPeerId: this.selfPeerId, stream } })
      },
      (e: unknown) => {
        // Пользователь закрыл окно выбора — это не ошибка.
        const name = typeof e === 'object' && e !== null && 'name' in e ? String(e.name) : ''
        if (name !== 'NotAllowedError' && name !== 'AbortError')
          this.fail('screen', 'Не удалось получить доступ к экрану', e)
      },
    )
  }

  stopScreenShare(): void {
    this.screenResuming = false
    if (!this.screenTrack) return
    this.dropLocalScreen()
    if (this.callId) this.sig.request('call.screen.stop', { call_id: this.callId }).catch(() => {})
    const sharer = this.state().screen.sharerPeerId
    if (sharer === this.selfPeerId)
      this.patch({ screen: { ...this.state().screen, sharerPeerId: null, stream: null } })
  }

  resumeAudio(): Promise<void> {
    return this.playback.resume()
  }

  onEvent(fn: (e: CallEngineEvent) => void): () => void {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }

  dispose(): void {
    if (this.state().phase !== 'idle' && this.state().phase !== 'ended') void this.leave()
    else this.resetCall()
    for (const u of this.unsubs) u()
    this.unsubs.length = 0
    this.md?.removeEventListener?.('devicechange', this.onDeviceChange)
    this.listeners.clear()
  }

  // =================== вход ===================

  private async sendJoin(isRejoin: boolean): Promise<void> {
    const target = this.target
    if (!target || this.joinInFlight) return
    const gen = this.gen
    this.joinInFlight = true
    if (isRejoin) this.rejoinPending = true
    this.counters.joins++
    if (!isRejoin) this.patch({ phase: 'joining' })
    const payload = 'chatId' in target ? { chat_id: target.chatId } : {}
    const rec: JoinRecord = {
      gen,
      key: targetKey(target),
      isRejoin,
      status: 'pending',
      matched: false,
      callId: null,
      lostAt: 0,
      released: false,
    }
    // Без открытого канала запрос до сервера не дойдёт — и ответа на него ждать нечего.
    const wasOpen = this.sig.status ? isOpenStatus(this.sig.status()) : true
    this.joins.push(rec)
    try {
      const ack = await this.sig.request('call.join', payload)
      if (rec.matched) {
        // call.state пришёл раньше ack: вход уже обработан (принят или брошен) в onState.
        this.forgetJoin(rec)
        return
      }
      rec.status = 'acked'
      rec.callId = ack.call_id ?? null
      if (gen !== this.gen) {
        // Вышли, пока шёл вход: сервер всё же дал место — освобождаем его (если не входим снова).
        this.releaseAbandoned(rec)
        return
      }
      if (ack.call_id && !this.callId) this.callId = ack.call_id
    } catch (e) {
      if (rec.matched) {
        // call.state уже пришёл: мы в звонке, потерян только ack.
        this.forgetJoin(rec)
        return
      }
      const code = signalingErrorCode(e)
      if (code || !wasOpen) this.forgetJoin(rec)
      else {
        // Таймаут или обрыв: сервер мог вход и выполнить — ответ (call.state) может ещё прийти.
        rec.status = 'lost'
        rec.lostAt = Date.now()
      }
      if (gen !== this.gen) return
      this.rejoinPending = false
      if (this.state().phase === 'ended') return
      if (code === 'room_full') this.end('room_full')
      else if (code === 'call_ended' || code === 'not_found') this.end('ended')
      else if (code === 'busy' && isRejoin && this.unanswered) {
        // Наш вызов закончился, пока нас не было, а в чате уже звонит чужой (PROTOCOL.md §4).
        this.end('ended')
      } else if (code) {
        this.patch({ phase: 'failed' })
        this.fail(code, 'Не удалось войти в звонок', e)
      } else if (!isRejoin) {
        this.patch({ phase: 'failed' })
        this.fail('network', 'Нет связи с сервером', e)
      }
      // При повторном входе без кода (канал снова оборвался) остаёмся в reconnecting и ждём ready.
    } finally {
      if (gen === this.gen) this.joinInFlight = false
    }
  }

  private forgetJoin(rec: JoinRecord): void {
    const i = this.joins.indexOf(rec)
    if (i >= 0) this.joins.splice(i, 1)
  }

  /**
   * `call.state`, пришедший в ответ на наш `call.join`: самый ранний ещё не сопоставленный вход
   * в тот же звонок — ждущий ответа или с ack (порядок `ack` / `call.state` любой), иначе —
   * самый ранний отклонённый без кода в пределах окна. `null` — вход сделал не движок (Ф11).
   * Вход без ack остаётся в списке помеченным (`matched`), чтобы его поздний ack пропустить.
   */
  private takeJoinFor(st: CallState): JoinRecord | null {
    const now = Date.now()
    this.joins = this.joins.filter(
      (r) => r.status !== 'lost' || now - r.lostAt < LOST_JOIN_WINDOW_MS,
    )
    const open = this.joins.filter((r) => !r.matched)
    const rec =
      open.find((r) => r.status !== 'lost' && joinMatches(r, st)) ??
      open.find((r) => r.status === 'lost' && joinMatches(r, st)) ??
      null
    if (!rec) return null
    rec.matched = true
    rec.callId = st.call_id
    if (rec.status !== 'pending') this.forgetJoin(rec)
    return rec
  }

  /**
   * Освободить место брошенного входа. Не шлём `call.leave`, если движок уже входит (или вошёл)
   * в тот же звонок: сервер сам заменит прежнее место новым, а `call.leave` по общему `call_id`
   * групповой комнаты мог бы освободить и новое.
   */
  private releaseAbandoned(rec: JoinRecord, callId = rec.callId): void {
    if (rec.released || !callId) return
    const entering =
      this.callId === callId ||
      this.joins.some(
        (r) =>
          r !== rec && r.gen === this.gen && !r.matched && r.status !== 'lost' && r.key === rec.key,
      )
    if (entering) return
    rec.released = true
    this.log(`releasing place in ${callId} from an abandoned call.join`)
    this.sig.request('call.leave', { call_id: callId }).catch(() => {})
  }

  private onReady(recovered: boolean, callIds: string[]): void {
    if (!recovered) return
    // Новое соединение после обрыва: ответы на команды старого уже не придут.
    this.joins = []
    const phase = this.state().phase
    if (phase === 'active' || phase === 'reconnecting' || phase === 'joining') {
      if (this.callId && !callIds.includes(this.callId) && !this.unanswered) {
        // Пока нас не было, звонок закончился. Неотвеченный вызов так не проверить — о его
        // конце скажет ответ на повторный вход (`error {not_found}`).
        this.end('ended')
        return
      }
      this.log('signaling recovered, rejoining')
      this.patch({ phase: 'reconnecting' })
      void this.sendJoin(true)
    }
  }

  private onDisconnect(): void {
    this.joins = []
    const phase = this.state().phase
    // Медиасоединения не трогаем: звук обычно продолжает идти.
    if (phase === 'active' || phase === 'joining') this.patch({ phase: 'reconnecting' })
  }

  // =================== кадры сервера ===================

  private async onState(st: CallState): Promise<void> {
    const phase = this.state().phase
    const rec = this.takeJoinFor(st)
    if (rec) {
      const abandoned = rec.gen !== this.gen
      // Отклонённый без кода первый вход: пользователь уже видит `failed` — молча не входим.
      // Отклонённый повторный вход при `reconnecting` — это наш текущий вход, принимаем.
      const stale = rec.status === 'lost' && !(rec.isRejoin && phase === 'reconnecting')
      if (abandoned || stale) {
        // Ответ на брошенный вход (в любой фазе, в том числе после нового входа): не принимаем —
        // иначе возьмём чужое место и микрофон без жеста; место освобождаем.
        this.abandonedPeerIds.add(st.self_peer_id)
        this.releaseAbandoned(rec, st.call_id)
        return
      }
      if (rec.status === 'lost') this.rejoinPending = true
    }
    const wasRejoin = this.rejoinPending
    if (this.callId && st.call_id !== this.callId && this.rejoinPending) {
      // Повторный вход после обрыва попал в новый звонок: прежний закончился, пока нас не было.
      // Новый (пустой) звонок нам не нужен — выходим из него.
      this.sig.request('call.leave', { call_id: st.call_id }).catch(() => {})
      this.end('ended')
      return
    }
    if (this.callId && st.call_id !== this.callId) {
      // Перешли в другой звонок (например, приняли личный вызов поверх группового).
      this.closeAllLinks()
      this.peers.clear()
      this.replacements.clear()
    }
    // `failed` без своего входа: первый вход не удался, а в звонок нас ввели мимо движка.
    const adopted = phase === 'idle' || phase === 'ended' || (phase === 'failed' && !rec)
    if (adopted) {
      // Вход сделал не движок (call.invite / call.accept из Ф11) — подхватываем.
      this.resetCall()
      const selfPeer = st.peers.find((p) => p.peer_id === st.self_peer_id)
      const isGuest = selfPeer?.is_guest ?? false
      this.target = isGuest ? { guest: true } : { chatId: st.chat_id }
      this.lastTarget = this.target
      this.store.setState({
        ...initialCallState(),
        phase: 'joining',
        isGuest,
        output: this.state().output,
        mic: { ...this.state().mic, status: 'idle', muted: false, stream: null },
        screen: {
          sharerPeerId: null,
          stream: null,
          canShareScreen: canShareScreen(this.md, isGuest),
        },
      })
      this.ice.start()
      void this.acquireMic(null).then(() => this.sendMedia())
    }

    const newSelf = st.self_peer_id !== this.selfPeerId
    this.rejoinPending = false
    if (newSelf && this.selfPeerId) this.previousSelfIds.add(this.selfPeerId)
    // Сигналы, поставленные от прежнего места, сервер уже не примет; соединения
    // пересогласуются от нового `peer_id`.
    if (newSelf) this.signals.reset()
    this.callId = st.call_id
    this.unanswered = st.state === 'ringing'
    this.selfPeerId = st.self_peer_id
    this.selfInfo = st.peers.find((p) => p.peer_id === st.self_peer_id) ?? null

    // Сверка участников.
    const present = new Set<string>()
    for (const p of st.peers) {
      if (p.peer_id === st.self_peer_id) continue
      present.add(p.peer_id)
      this.upsertPeer(p)
    }
    for (const [id, info] of [...this.peers]) {
      if (!present.has(id)) this.removePeer(info)
    }
    for (const key of [...this.links.keys()]) {
      if (!present.has(key) && !this.replacements.has(key)) this.closeLink(key)
    }

    this.patch({
      phase: 'active',
      callId: st.call_id,
      kind: st.kind,
      startedAt: st.started_at,
      capacity: st.capacity,
      selfPeerId: st.self_peer_id,
      error: null,
    })
    // Повторный вход снимает наш показ на сервере (screen_peer_id: null), но захват экрана
    // жив — не гасим его, а просим показ заново: зрителям не нужно ждать, а нам — снова
    // выбирать окно.
    const sharingLive = wasRejoin && newSelf && this.screenTrack?.readyState === 'live'
    const resumeScreen = sharingLive && st.screen_peer_id === null
    // Пока нас не было, показывать начал другой — наш показ гаснет (setScreenSharer), сообщаем.
    const lostScreen =
      sharingLive && st.screen_peer_id !== null && st.screen_peer_id !== st.self_peer_id
    if (resumeScreen) this.screenResuming = true
    this.setScreenSharer(st.screen_peer_id)
    this.startTimer()
    if (resumeScreen) void this.resumeScreenShare(st.call_id)
    if (lostScreen) this.emit({ type: 'screen_busy' })

    if (newSelf) {
      // Мы вошли (или вошли заново): шлём offer каждому. Живые соединения не закрываем —
      // собеседник узнает их по `o=` и переназначит на наш новый peer_id.
      this.sendMedia()
      const servers = await this.ice.get()
      if (this.selfPeerId !== st.self_peer_id) return
      for (const p of st.peers) {
        if (p.peer_id === st.self_peer_id) continue
        const existing = this.links.get(p.peer_id)
        if (existing) existing.reoffer()
        else this.createLink(p.peer_id, true, servers)
      }
    }
    this.refreshParticipants()
    this.applyLimits()
  }

  private onPeerJoined(callId: string, p: CallPeer): void {
    if (callId !== this.callId || p.peer_id === this.selfPeerId) return
    if (this.peers.has(p.peer_id)) {
      this.upsertPeer(p)
      this.refreshParticipants()
      return
    }
    const pending = p.user_id !== null ? this.replacements.findByUser(p.user_id) : undefined
    if (pending) {
      // Тот же пользователь вернулся: плитка переходит на новый peer_id без «вышел/вошёл».
      const old = this.peers.get(pending.oldPeerId)
      const info = this.upsertPeer(p)
      info.linkKey = pending.oldPeerId
      if (old) {
        info.speaking = old.speaking
        info.quality = old.quality
        info.detector = old.detector
        this.peers.delete(old.peerId)
      }
    } else {
      const info = this.upsertPeer(p)
      if (p.is_guest && this.replacements.mayMatch({ userId: null, isGuest: true })) {
        info.hidden = true
      } else {
        this.emit({ type: 'peer_joined', peerId: p.peer_id, userId: p.user_id, name: p.name })
      }
    }
    this.refreshParticipants()
    this.applyLimits()
  }

  private onPeerUpdated(callId: string, p: CallPeer): void {
    if (callId !== this.callId) return
    if (p.peer_id === this.selfPeerId) {
      this.selfInfo = p
      return
    }
    if (!this.peers.has(p.peer_id)) return
    this.upsertPeer(p)
    this.refreshParticipants()
  }

  private onPeerLeft(callId: string, peerId: string, reason: 'left' | 'lost' | 'replaced'): void {
    // Место брошенного входа, заменённое новым входом, — не наше текущее.
    if (this.abandonedPeerIds.delete(peerId)) return
    if (callId !== this.callId) return
    if (peerId === this.selfPeerId) {
      if (reason === 'replaced' && this.rejoinPending) return // наше же место, заменённое повторным входом
      if (reason === 'replaced') this.end('replaced')
      else if (reason === 'left') {
        if (!this.leaving) this.end('kicked')
      } else {
        // Сервер счёл нас потерянными — входим заново.
        this.patch({ phase: 'reconnecting' })
        void this.sendJoin(true)
      }
      return
    }
    // Наше прежнее место после собственного повторного входа.
    if (this.previousSelfIds.has(peerId)) return
    const info = this.peers.get(peerId)
    if (reason === 'replaced') {
      const link = this.links.get(info?.linkKey ?? peerId)
      if (link && info) {
        this.replacements.add({
          oldPeerId: peerId,
          userId: info.userId,
          isGuest: info.isGuest,
          remoteSessionId: link.remoteSessionId,
          deadline: Date.now() + REPLACEMENT_HOLD_MS,
        })
        this.replacementTimers.set(
          peerId,
          setTimeout(() => this.expireReplacements(), REPLACEMENT_HOLD_MS + 10),
        )
        info.serverReconnecting = true
        this.refreshParticipants()
      } else if (info) {
        this.removePeer(info)
        this.refreshParticipants()
      }
      return
    }
    if (!info) return
    this.removePeer(info)
    if (!info.hidden)
      this.emit({
        type: reason === 'lost' ? 'peer_lost' : 'peer_left',
        peerId,
        userId: info.userId,
        name: info.name,
      })
    if (this.state().screen.sharerPeerId === peerId) this.setScreenSharer(null)
    this.refreshParticipants()
    this.applyLimits()
  }

  private onScreen(callId: string, peerId: string | null): void {
    if (callId !== this.callId) return
    this.setScreenSharer(peerId)
  }

  private onSignal(callId: string, from: string, kind: SignalKind, data: SignalData): void {
    if (callId !== this.callId || !this.selfPeerId) return
    let link = this.links.get(from)
    if (!link) {
      if (kind !== 'description' || data?.type !== 'offer') return // кандидаты без соединения — прежнего поколения
      link = this.adoptOrCreateForOffer(from, data)
    }
    link.handleSignal(kind, data)
  }

  private onEnded(
    callId: string,
    reason: CallStoreState['serverEndReason'],
    durationSec: number | undefined,
  ): void {
    if (callId !== this.callId) return
    this.end('ended', reason, durationSec ?? null)
  }

  // =================== переназначение ===================

  private adoptOrCreateForOffer(from: string, data: Record<string, unknown>): PeerLink {
    const info = this.peers.get(from)
    const sessionId = PeerLink.offerSessionId(data)
    const { matched, rejected } = this.replacements.matchOffer(
      { userId: info?.userId ?? null, isGuest: info?.isGuest ?? false, sessionId },
      Date.now(),
    )
    for (const old of rejected) this.dropReplaced(old)
    if (matched) {
      const link = this.links.get(matched)
      this.clearReplacementTimer(matched)
      if (link) {
        this.log(`reassigning connection ${matched} -> ${from}`)
        this.links.delete(matched)
        this.signals.drop(matched)
        link.rekey(from)
        this.links.set(from, link)
        const old = this.peers.get(matched)
        if (old) {
          if (info) {
            info.speaking = old.speaking
            info.quality = old.quality
            info.detector = old.detector
          }
          this.peers.delete(matched)
        }
        if (info) {
          info.linkKey = from
          info.hidden = false
        }
        this.refreshParticipants()
        return link
      }
    }
    if (info) {
      info.linkKey = from
      if (info.hidden) {
        info.hidden = false
        this.emit({ type: 'peer_joined', peerId: from, userId: info.userId, name: info.name })
      }
    }
    const link = this.createLink(from, false, this.ice.peek())
    this.refreshParticipants()
    return link
  }

  /** Прежнее соединение того же человека больше не нужно (другое устройство / таймаут). */
  private dropReplaced(oldPeerId: string): void {
    this.clearReplacementTimer(oldPeerId)
    this.replacements.remove(oldPeerId)
    this.closeLink(oldPeerId)
    const old = this.peers.get(oldPeerId)
    if (old) this.peers.delete(oldPeerId)
    for (const info of this.peers.values())
      if (info.linkKey === oldPeerId) info.linkKey = info.peerId
  }

  private expireReplacements(): void {
    for (const it of this.replacements.takeExpired(Date.now())) {
      this.log(`replacement of ${it.oldPeerId} expired`)
      this.dropReplaced(it.oldPeerId)
    }
    // Скрытые гости, которым больше не с кем совпасть, — показываем.
    for (const info of this.peers.values()) {
      if (info.hidden && !this.replacements.mayMatch(info)) {
        info.hidden = false
        this.emit({
          type: 'peer_joined',
          peerId: info.peerId,
          userId: info.userId,
          name: info.name,
        })
      }
    }
    this.refreshParticipants()
    this.applyLimits()
  }

  private clearReplacementTimer(peerId: string): void {
    const t = this.replacementTimers.get(peerId)
    if (t) clearTimeout(t)
    this.replacementTimers.delete(peerId)
  }

  // =================== соединения ===================

  private createLink(remotePeerId: string, initiator: boolean, servers: RTCIceServer[]): PeerLink {
    this.closeLink(remotePeerId)
    const link = new PeerLink({
      remotePeerId,
      selfPeerId: () => this.selfPeerId ?? '',
      initiator,
      iceServers: servers,
      sendSignal: (to, kind, data) => {
        if (!this.callId) return
        this.signals.enqueue({ callId: this.callId, to, kind, data })
      },
      localTracks: () => ({ audio: this.micTrack, video: this.screenTrack }),
      onRemoteAudio: (l, stream) => {
        const id = this.linkIds.get(l)!
        if (stream) this.playback.attach(id, stream)
        else this.playback.detach(id)
        this.refreshParticipants()
      },
      onRemoteVideo: () => this.refreshScreenStream(),
      onState: () => this.refreshParticipants(),
      onNegotiated: (l) => l.applyLimits(this.participantCount()),
      counters: this.counters,
      ...(this.deps.createPeerConnection
        ? { createPeerConnection: this.deps.createPeerConnection }
        : {}),
      ...(this.deps.log ? { log: this.deps.log } : {}),
    })
    this.linkIds.set(link, `l${this.nextLinkId++}`)
    this.links.set(remotePeerId, link)
    return link
  }

  private closeLink(key: string): void {
    const link = this.links.get(key)
    if (!link) return
    this.links.delete(key)
    this.signals.drop(key)
    link.close()
  }

  private closeAllLinks(): void {
    for (const k of [...this.links.keys()]) this.closeLink(k)
  }

  private linkOf(peerId: string): PeerLink | undefined {
    const info = this.peers.get(peerId)
    return this.links.get(info?.linkKey ?? peerId)
  }

  private applyLimits(): void {
    const n = this.participantCount()
    for (const l of this.links.values()) l.applyLimits(n)
  }

  private participantCount(): number {
    let n = this.selfPeerId ? 1 : 0
    for (const p of this.peers.values()) if (!p.hidden) n++
    return n
  }

  // =================== участники ===================

  private upsertPeer(p: CallPeer): PeerInfo {
    const prev = this.peers.get(p.peer_id)
    const info: PeerInfo = {
      peerId: p.peer_id,
      userId: p.user_id,
      name: p.name,
      isGuest: p.is_guest,
      muted: p.muted,
      micAvailable: p.mic_available,
      serverReconnecting: p.reconnecting,
      joinedAt: p.joined_at,
      linkKey: prev?.linkKey ?? p.peer_id,
      speaking: prev?.speaking ?? false,
      quality: prev?.quality ?? 'unknown',
      detector: prev?.detector ?? new SpeakingDetector(),
      hidden: prev?.hidden ?? false,
    }
    if (info.muted || !info.micAvailable) {
      info.detector.reset()
      info.speaking = false
    }
    this.peers.set(p.peer_id, info)
    return info
  }

  private removePeer(info: PeerInfo): void {
    this.peers.delete(info.peerId)
    this.closeLink(info.linkKey)
    if (info.linkKey !== info.peerId) this.closeLink(info.peerId)
  }

  private refreshParticipants(): void {
    const st = this.state()
    const list: Participant[] = []
    const self = this.selfInfo
    if (self && this.selfPeerId) {
      list.push({
        peerId: self.peer_id,
        userId: self.user_id,
        name: self.name,
        isGuest: self.is_guest,
        isSelf: true,
        muted: st.mic.muted,
        micAvailable: st.mic.status === 'live',
        speaking: this.selfDetector.speaking,
        connection: 'connected',
        quality: 'unknown',
        audioStream: null,
        joinedAt: self.joined_at,
      })
    }
    for (const info of this.peers.values()) {
      if (info.hidden) continue
      const link = this.links.get(info.linkKey)
      const connection: PeerConnectionState = info.serverReconnecting
        ? 'reconnecting'
        : (link?.state ?? 'connecting')
      list.push({
        peerId: info.peerId,
        userId: info.userId,
        name: info.name,
        isGuest: info.isGuest,
        isSelf: false,
        muted: info.muted,
        micAvailable: info.micAvailable,
        speaking: info.speaking,
        connection,
        quality: info.quality,
        audioStream: link?.remoteAudio ?? null,
        joinedAt: info.joinedAt,
      })
    }
    const sorted = sortParticipants(list)
    if (!sameParticipants(st.participants, sorted)) this.patch({ participants: sorted })
  }

  // =================== микрофон ===================

  /** getUserMedia вызывается синхронно (в requestMic) — безопасно из жеста. */
  private acquireMic(deviceId: string | null): Promise<void> {
    const gen = this.gen
    const prevStatus = this.state().mic.status
    const p = requestMic(this.md, deviceId)
    if (prevStatus !== 'live') this.patch({ mic: { ...this.state().mic, status: 'pending' } })
    return p.then((r) => {
      if (gen !== this.gen) {
        // Пока спрашивали разрешение, звонок закончился (или начался другой) — поток не нужен.
        if (!('error' in r)) r.stream.getTracks().forEach((t) => t.stop())
        return
      }
      if ('error' in r) {
        // Новое устройство не открылось, но старое живо — остаёмся на нём.
        if (this.micTrack && this.micTrack.readyState === 'live') {
          this.fail(r.error, 'Не удалось переключить микрофон', null)
          this.patch({ mic: { ...this.state().mic, status: 'live' } })
          return
        }
        this.setMicTrack(null, null)
        this.patch({ mic: { ...this.state().mic, status: r.error, stream: null } })
        void this.refreshDevices()
        return
      }
      const track = r.stream.getAudioTracks()[0] ?? null
      if (!track) {
        r.stream.getTracks().forEach((t) => t.stop())
        this.patch({ mic: { ...this.state().mic, status: 'missing' } })
        return
      }
      if (this.state().phase === 'ended' || this.state().phase === 'idle') {
        // Пока спрашивали разрешение, звонок закончился.
        r.stream.getTracks().forEach((t) => t.stop())
        return
      }
      this.setMicTrack(r.stream, track)
      const selectedId = track.getSettings().deviceId ?? deviceId
      this.patch({
        mic: {
          ...this.state().mic,
          status: 'live',
          stream: r.stream,
          selectedId: selectedId ?? null,
        },
      })
      void this.refreshDevices()
    })
  }

  private setMicTrack(stream: MediaStream | null, track: MediaStreamTrack | null): void {
    const old = this.micTrack
    const oldStream = this.micStream
    this.micStream = stream
    this.micTrack = track
    if (track) {
      track.enabled = !this.state().mic.muted
      track.addEventListener('ended', () => {
        if (this.micTrack === track) this.onMicLost()
      })
    }
    for (const l of this.links.values()) l.setLocalTrack('audio', track)
    if (old && old !== track) old.stop()
    if (oldStream && oldStream !== stream)
      oldStream.getTracks().forEach((t) => t !== track && t.stop())
    if (!track && this.selfDetector.reset()) this.refreshParticipants()
    this.refreshParticipants()
  }

  private onMicLost(): void {
    this.emit({ type: 'mic_device_lost' })
    this.log('microphone lost, switching to default')
    void this.acquireMic(null).then(() => this.sendMedia())
  }

  private async handleDeviceChange(): Promise<void> {
    await this.refreshDevices()
    const st = this.state()
    if (st.mic.status !== 'live' || !this.micTrack) return
    const id = st.mic.selectedId
    if (this.micTrack.readyState === 'ended' || (id && !st.mic.devices.some((d) => d.id === id))) {
      // Отключили выбранное устройство на лету.
      if (st.mic.devices.length > 0 || this.micTrack.readyState === 'ended') this.onMicLost()
    }
  }

  private async refreshDevices(): Promise<void> {
    const { inputs, outputs } = await listDevices(this.md)
    const st = this.state()
    this.patch({
      mic: { ...st.mic, devices: inputs },
      output: { ...st.output, devices: outputs },
    })
  }

  private sendMedia(): void {
    const st = this.state()
    if (!this.callId || !this.selfPeerId) return
    if (st.phase !== 'active' && st.phase !== 'reconnecting') return
    this.sig.send({
      type: 'call.media',
      payload: {
        call_id: this.callId,
        muted: st.mic.muted,
        mic_available: st.mic.status === 'live',
      },
    })
  }

  // =================== экран ===================

  private setScreenSharer(peerId: string | null): void {
    if (
      peerId !== this.selfPeerId &&
      this.screenTrack &&
      !(this.screenResuming && peerId === null)
    ) {
      // Сервер снял наш показ (или показывает другой) — гасим у себя без кадра.
      this.dropLocalScreen()
    }
    const st = this.state()
    if (st.screen.sharerPeerId !== peerId)
      this.patch({ screen: { ...st.screen, sharerPeerId: peerId } })
    this.refreshScreenStream()
  }

  /** Повторить `call.screen.start` после повторного входа, не трогая захват. */
  private async resumeScreenShare(callId: string): Promise<void> {
    const gen = this.gen
    const track = this.screenTrack
    try {
      await this.sig.request('call.screen.start', { call_id: callId })
      if (gen !== this.gen) return
      this.screenResuming = false
      if (this.screenTrack !== track) return // пользователь сам остановил показ
      this.patch({ screen: { ...this.state().screen, sharerPeerId: this.selfPeerId } })
      this.refreshScreenStream()
    } catch (e) {
      if (gen !== this.gen) return
      this.screenResuming = false
      const code = signalingErrorCode(e)
      // Кадр call.screen о чужом показе мог прийти раньше ошибки и уже погасить захват —
      // сообщить о занятом экране всё равно нужно.
      if (code === 'screen_busy') this.emit({ type: 'screen_busy' })
      if (this.screenTrack !== track) return
      this.dropLocalScreen()
      this.refreshScreenStream()
      if (code !== 'screen_busy')
        this.fail(code ?? 'screen', 'Показ экрана прервался при переподключении', e)
    }
  }

  private refreshScreenStream(): void {
    const st = this.state()
    const sharer = st.screen.sharerPeerId
    let stream: MediaStream | null = null
    if (sharer && sharer === this.selfPeerId) stream = this.screenStream
    else if (sharer) {
      const track = this.linkOf(sharer)?.remoteVideo ?? null
      if (track) {
        stream = this.remoteScreen.get(track) ?? new MediaStream([track])
        this.remoteScreen.set(track, stream)
      }
    }
    if (st.screen.stream !== stream) this.patch({ screen: { ...st.screen, stream } })
  }

  private dropLocalScreen(): void {
    const track = this.screenTrack
    this.screenTrack = null
    this.screenStream?.getTracks().forEach((t) => t.stop())
    this.screenStream = null
    track?.stop()
    for (const l of this.links.values()) l.setLocalTrack('video', null)
  }

  // =================== таймер «говорит» и качества ===================

  private startTimer(): void {
    if (this.timer) return
    this.timer = setInterval(() => this.tick(), TICK_MS)
  }

  private stopTimer(): void {
    if (this.timer) clearInterval(this.timer)
    this.timer = null
  }

  private tick(): void {
    const t0 = performance.now()
    this.tickNo++
    this.counters.ticks++
    const now = Date.now()
    let changed = false

    for (const info of this.peers.values()) {
      const link = this.links.get(info.linkKey)
      let level: number | null = null
      if (link && !info.muted && info.micAvailable) {
        const rx = link.audioReceiver()
        level = rx ? receiverLevel(rx) : null
        if (level === null) level = link.lastStats?.inboundLevel ?? null
      }
      if (info.detector.update(level, now)) {
        info.speaking = info.detector.speaking
        changed = true
      }
    }

    // Свой уровень — из статистики отправителя (media-source), один запрос на тик.
    const muted = this.state().mic.muted
    if (this.micTrack && !muted) {
      const first = this.links.values().next().value as PeerLink | undefined
      const sender = first?.audioSender()
      if (sender) {
        sender.getStats().then(
          (r) => {
            let lvl: number | null = null
            r.forEach((s: Record<string, unknown>) => {
              if (s.type === 'media-source' && typeof s.audioLevel === 'number') lvl = s.audioLevel
            })
            this.selfLevel = lvl
          },
          () => {
            this.selfLevel = null
          },
        )
      } else this.selfLevel = null
      if (this.selfDetector.update(this.selfLevel, now)) changed = true
    } else if (this.selfDetector.reset()) changed = true

    if (this.tickNo % STATS_EVERY === 0) void this.sampleQuality()
    if (changed) this.refreshParticipants()
    this.counters.tickMs += performance.now() - t0
  }

  private async sampleQuality(): Promise<void> {
    const t0 = performance.now()
    let changed = false
    await Promise.all(
      [...this.peers.values()].map(async (info) => {
        const link = this.links.get(info.linkKey)
        if (!link) return
        const s = await link.sampleStats()
        if (!s) return
        const loss = s.audioIn ? lossPercent(link.prevAudioIn, s.audioIn) : null
        link.prevAudioIn = s.audioIn
        const q =
          link.state === 'connected'
            ? classifyQuality({ rttMs: s.rttMs, lossPct: loss })
            : 'unknown'
        if (q !== info.quality) {
          info.quality = q
          changed = true
        }
      }),
    )
    this.counters.statsMs += performance.now() - t0
    if (changed) this.refreshParticipants()
  }

  // =================== завершение ===================

  private end(
    reason: EndReason,
    serverReason: CallStoreState['serverEndReason'] = null,
    durationSec: number | null = null,
  ): void {
    if (this.state().phase === 'ended') return
    this.resetCall()
    this.target = null
    this.patch({
      phase: 'ended',
      endReason: reason,
      serverEndReason: serverReason,
      durationSec,
      participants: [],
      mic: { ...this.state().mic, status: 'idle', stream: null },
      screen: { ...this.state().screen, sharerPeerId: null, stream: null },
      audioBlocked: false,
    })
  }

  /** Закрыть всё локальное, не трогая фазу. */
  private resetCall(): void {
    this.gen++
    this.unanswered = false
    this.screenResuming = false
    this.stopTimer()
    this.closeAllLinks()
    this.signals.reset()
    for (const t of this.replacementTimers.values()) clearTimeout(t)
    this.replacementTimers.clear()
    this.replacements.clear()
    this.peers.clear()
    this.dropLocalScreen()
    this.setMicTrack(null, null)
    this.playback.dispose()
    this.ice.stop()
    this.selfDetector.reset()
    this.callId = null
    this.selfPeerId = null
    this.selfInfo = null
    this.previousSelfIds.clear()
    this.leaving = false
    this.joinInFlight = false
    this.rejoinPending = false
    // Сопоставленные входы закрыты: до следующего входа они доживать не должны (их поздний
    // ack узнаётся по флагу на самой записи). Несопоставленные остаются — их call.state ещё
    // придёт, и место брошенного входа нужно освободить.
    this.joins = this.joins.filter((r) => !r.matched)
  }

  // =================== служебное ===================

  private state(): CallStoreState {
    return this.store.getState()
  }

  private patch(p: Partial<CallStoreState>): void {
    this.store.setState(p)
  }

  private emit(e: CallEngineEvent): void {
    for (const fn of this.listeners) {
      try {
        fn(e)
      } catch (err) {
        this.log(`event listener failed: ${String(err)}`)
      }
    }
  }

  private fail(code: string, message: string, cause: unknown): void {
    if (cause) this.log(`${code}: ${String(cause)}`)
    this.patch({ error: { code, message } })
    this.emit({ type: 'error', code, message })
  }

  private log(msg: string): void {
    this.deps.log?.(msg)
  }
}

function sameParticipants(a: Participant[], b: Participant[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) {
    const x = a[i]!
    const y = b[i]!
    for (const k of Object.keys(x) as (keyof Participant)[]) if (x[k] !== y[k]) return false
  }
  return true
}

function delay(ms: number): Promise<void> {
  return new Promise((r) => setTimeout(r, ms))
}

export type { MicStatus }
