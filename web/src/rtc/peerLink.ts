// Одно соединение с одним собеседником. Объект живёт дольше своего RTCPeerConnection:
// при пересоздании соединения или переназначении собеседника на новый `peer_id`
// (переподключение сигнального канала) он сохраняется, меняется только начинка.

import type { SignalKind } from '@/api/generated/ws'
import {
  AUDIO_MAX_BITRATE,
  SCREEN_MAX_FRAMERATE,
  applySenderLimits,
  mungeOpus,
  screenMaxBitrate,
} from './bitrate'
import {
  CandidateQueue,
  DISCONNECTED_GRACE_MS,
  isOfferCollision,
  isPolite,
  parseIceUfrag,
  parseSdpOrigin,
  pickTransceiver,
  recreateAfterMs,
  recreateBackoffMs,
  remoteDescriptionAction,
} from './negotiation'
import { type LinkStatsSample, readLinkStats } from './speaking'
import type { PeerConnectionState } from './store'

export interface LinkCounters {
  offersSent: number
  answersSent: number
  offersIgnored: number
  iceRestarts: number
  recreations: number
  candidatesDropped: number
  reassignments: number
}

export function newCounters(): LinkCounters {
  return {
    offersSent: 0,
    answersSent: 0,
    offersIgnored: 0,
    iceRestarts: 0,
    recreations: 0,
    candidatesDropped: 0,
    reassignments: 0,
  }
}

export interface PeerLinkDeps {
  remotePeerId: string
  /** Текущий собственный `peer_id` (меняется при повторном входе). */
  selfPeerId(): string
  /** true — мы первыми создаём места под дорожки и шлём offer. */
  initiator: boolean
  iceServers: RTCIceServer[]
  sendSignal(to: string, kind: SignalKind, data: Record<string, unknown> | null): void
  localTracks(): { audio: MediaStreamTrack | null; video: MediaStreamTrack | null }
  onRemoteAudio(link: PeerLink, stream: MediaStream | null): void
  onRemoteVideo(link: PeerLink, track: MediaStreamTrack | null): void
  onState(link: PeerLink, state: PeerConnectionState): void
  /** Согласование завершилось (stable) — можно выставлять битрейт. */
  onNegotiated(link: PeerLink): void
  counters: LinkCounters
  createPeerConnection?(cfg: RTCConfiguration): RTCPeerConnection
  log?(msg: string): void
}

export class PeerLink {
  remotePeerId: string
  pc!: RTCPeerConnection
  state: PeerConnectionState = 'connecting'
  /** `o=` sess-id удалённого соединения из последнего применённого описания. */
  remoteSessionId: string | null = null
  remoteAudio: MediaStream | null = null
  remoteVideo: MediaStreamTrack | null = null
  lastStats: LinkStatsSample | null = null
  prevAudioIn: { lost: number; received: number } | null = null

  private readonly deps: PeerLinkDeps
  private iceServers: RTCIceServer[]
  private makingOffer = false
  private ignoreOffer = false
  private candidates = new CandidateQueue()
  private chain: Promise<void> = Promise.resolve()
  private graceTimer: ReturnType<typeof setTimeout> | null = null
  private watchdog: ReturnType<typeof setTimeout> | null = null
  private recreateAttempts = 0
  private closed = false

  constructor(deps: PeerLinkDeps) {
    this.deps = deps
    this.remotePeerId = deps.remotePeerId
    this.iceServers = deps.iceServers
    this.createPc(deps.initiator)
  }

  get polite(): boolean {
    return isPolite(this.deps.selfPeerId(), this.remotePeerId)
  }

  get isClosed(): boolean {
    return this.closed
  }

  // ---------- сигналы от собеседника ----------

  handleSignal(kind: SignalKind, data: Record<string, unknown> | null): void {
    if (kind === 'description') {
      if (!data || typeof data.sdp !== 'string' || typeof data.type !== 'string') return
      const desc = { type: data.type as RTCSdpType, sdp: data.sdp }
      this.enqueue(() => this.applyDescription(desc))
    } else {
      const c = data as RTCIceCandidateInit | null
      this.enqueue(() => this.applyCandidate(c))
    }
  }

  /** `o=` sess-id offer, не применяя его (для решения о переназначении). */
  static offerSessionId(data: Record<string, unknown> | null): string | null {
    if (!data || data.type !== 'offer' || typeof data.sdp !== 'string') return null
    return parseSdpOrigin(data.sdp)?.sessionId ?? null
  }

  private async applyDescription(desc: { type: RTCSdpType; sdp: string }): Promise<void> {
    if (this.closed) return
    const sessionId = parseSdpOrigin(desc.sdp)?.sessionId ?? null
    const action = remoteDescriptionAction(this.remoteSessionId, desc.type, sessionId)
    if (action === 'recreate-and-offer') {
      this.log(`answer from a new remote session, recreating as offerer`)
      this.resetPc(true)
      return
    }
    if (action === 'recreate-and-answer') {
      this.log(`offer from a new remote session, recreating as answerer`)
      this.resetPc(false)
    }
    let pc = this.pc
    if (desc.type === 'answer' && pc.signalingState !== 'have-local-offer') return // запоздалый
    const collision = isOfferCollision({
      type: desc.type,
      makingOffer: this.makingOffer,
      signalingState: pc.signalingState,
    })
    this.ignoreOffer = !this.polite && collision
    if (this.ignoreOffer) {
      this.deps.counters.offersIgnored++
      return
    }
    if (collision && pc.signalingState === 'have-local-offer') {
      if (!pc.currentRemoteDescription) {
        // Встречное пересоздание: наше новое соединение ещё ни разу не согласовано. После
        // отката наши transceiver из addTransceiver не займут m-строки чужого offer — их станет
        // четыре. Поэтому начинаем с чистого соединения в роли отвечающего.
        this.log('offer collision on a fresh connection, recreating as answerer')
        this.resetPc(false)
        pc = this.pc
      } else {
        await pc.setLocalDescription({ type: 'rollback' })
      }
    }
    await pc.setRemoteDescription({ type: desc.type, sdp: mungeOpus(desc.sdp) })
    if (pc !== this.pc) return
    this.remoteSessionId = sessionId
    for (const c of this.candidates.setRemote(parseIceUfrag(desc.sdp))) await this.addCandidate(c)
    if (desc.type === 'offer') {
      this.bindLocalTracks()
      await pc.setLocalDescription()
      if (pc !== this.pc || !pc.localDescription) return
      this.deps.counters.answersSent++
      this.deps.sendSignal(this.remotePeerId, 'description', toPlain(pc.localDescription))
    }
    this.afterNegotiation()
  }

  private async applyCandidate(c: RTCIceCandidateInit | null): Promise<void> {
    if (this.closed) return
    const before = this.candidates.dropped
    const r = this.candidates.push(c)
    this.deps.counters.candidatesDropped += this.candidates.dropped - before
    if (r) await this.addCandidate(r.candidate)
  }

  private async addCandidate(c: RTCIceCandidateInit | null): Promise<void> {
    if (c === null || !c.candidate) return // конец кандидатов отдельно не применяем
    try {
      await this.pc.addIceCandidate(c)
    } catch (e) {
      if (!this.ignoreOffer) this.log(`addIceCandidate failed: ${String(e)}`)
    }
  }

  // ---------- локальные дорожки ----------

  /** Поставить дорожку в фиксированное место (без пересогласования). */
  setLocalTrack(kind: 'audio' | 'video', track: MediaStreamTrack | null): void {
    const t = this.transceiver(kind)
    if (!t) return
    if (t.sender.track === track) return
    t.sender
      .replaceTrack(track)
      .catch((e: unknown) => this.log(`replaceTrack failed: ${String(e)}`))
  }

  /** Ограничения битрейта (вызывать при смене числа участников). */
  applyLimits(participants: number): void {
    const a = this.transceiver('audio')
    const v = this.transceiver('video')
    if (a) void applySenderLimits(a.sender, { maxBitrate: AUDIO_MAX_BITRATE })
    if (v)
      void applySenderLimits(v.sender, {
        maxBitrate: screenMaxBitrate(participants),
        maxFramerate: SCREEN_MAX_FRAMERATE,
        degradationPreference: 'maintain-resolution',
      })
  }

  audioSender(): RTCRtpSender | null {
    return this.transceiver('audio')?.sender ?? null
  }

  audioReceiver(): RTCRtpReceiver | null {
    return this.transceiver('audio')?.receiver ?? null
  }

  // ---------- переподключение сигнального канала ----------

  /** Новый `peer_id` собеседника (то же соединение после его повторного входа). */
  rekey(remotePeerId: string): void {
    this.remotePeerId = remotePeerId
    this.deps.counters.reassignments++
  }

  /** Повторный offer после нашего повторного входа: соединение то же, адресат узнает его по `o=`. */
  reoffer(): void {
    this.enqueue(async () => {
      if (this.closed) return
      const pc = this.pc
      if (pc.connectionState === 'closed') {
        this.resetPc(true)
        return
      }
      if (pc.signalingState === 'have-local-offer') {
        await pc.setLocalDescription({ type: 'rollback' })
      } else if (pc.signalingState !== 'stable') {
        return
      }
      if (!this.transceiver('audio')) {
        // Мы были отвечающим и мест под дорожки ещё нет — пересоздаём как предлагающий.
        this.resetPc(true)
        return
      }
      await this.sendOffer(pc)
    })
  }

  // ---------- восстановление ICE ----------

  /** Отладка: вести себя так, будто ICE упал. */
  simulateFailure(): void {
    this.onConnectionState('failed')
  }

  /** Отладка или исчерпанный перезапуск: пересоздать соединение и заново предложить. */
  recreate(): void {
    this.resetPc(true)
  }

  setIceServers(servers: RTCIceServer[]): void {
    this.iceServers = servers
    try {
      this.pc.setConfiguration({ ...this.pc.getConfiguration(), iceServers: servers })
    } catch {
      // Некоторые браузеры не дают менять конфигурацию — новые серверы возьмёт следующее соединение.
    }
  }

  async sampleStats(): Promise<LinkStatsSample | null> {
    if (this.closed || this.pc.connectionState === 'closed') return null
    try {
      const report = await this.pc.getStats()
      this.lastStats = readLinkStats(report)
      return this.lastStats
    } catch {
      return null
    }
  }

  close(): void {
    if (this.closed) return
    this.closed = true
    this.clearTimers()
    this.pc.close()
    this.deps.onRemoteAudio(this, null)
    this.deps.onRemoteVideo(this, null)
  }

  // ---------- внутреннее ----------

  private createPc(asOfferer: boolean): void {
    const cfg: RTCConfiguration = { iceServers: this.iceServers, bundlePolicy: 'max-bundle' }
    const pc = this.deps.createPeerConnection
      ? this.deps.createPeerConnection(cfg)
      : new RTCPeerConnection(cfg)
    this.pc = pc
    this.makingOffer = false
    this.ignoreOffer = false
    this.remoteSessionId = null
    this.candidates.reset()

    pc.onicecandidate = (e) => {
      if (pc !== this.pc) return
      this.deps.sendSignal(
        this.remotePeerId,
        'candidate',
        e.candidate ? (e.candidate.toJSON() as Record<string, unknown>) : null,
      )
    }
    pc.onnegotiationneeded = () => {
      if (pc !== this.pc) return
      this.enqueue(() => this.sendOffer(pc))
    }
    pc.ontrack = (e) => {
      if (pc !== this.pc) return
      const t = e.track
      if (t.kind === 'audio') {
        this.remoteAudio = new MediaStream([t])
        this.deps.onRemoteAudio(this, this.remoteAudio)
      } else if (t.kind === 'video') {
        this.remoteVideo = t
        this.deps.onRemoteVideo(this, t)
      }
    }
    pc.onconnectionstatechange = () => {
      if (pc !== this.pc) return
      this.onConnectionState(pc.connectionState)
    }
    pc.onsignalingstatechange = () => {
      if (pc === this.pc && pc.signalingState === 'stable') this.afterNegotiation()
    }

    this.setState(this.recreateAttempts > 0 ? 'reconnecting' : 'connecting')
    this.armWatchdog()

    if (asOfferer) {
      // Фиксированные места: [0] — голос, [1] — экран. Отвечающий привяжет свои к тем же.
      const { audio, video } = this.deps.localTracks()
      pc.addTransceiver(audio ?? 'audio', { direction: 'sendrecv' })
      pc.addTransceiver(video ?? 'video', { direction: 'sendrecv' })
      // offer уйдёт из negotiationneeded
    }
  }

  private resetPc(asOfferer: boolean): void {
    const old = this.pc
    old.onicecandidate = null
    old.onnegotiationneeded = null
    old.ontrack = null
    old.onconnectionstatechange = null
    old.onsignalingstatechange = null
    old.close()
    this.deps.counters.recreations++
    this.remoteAudio = null
    this.remoteVideo = null
    this.deps.onRemoteVideo(this, null)
    this.createPc(asOfferer)
  }

  private async sendOffer(pc: RTCPeerConnection): Promise<void> {
    if (pc !== this.pc || this.closed) return
    try {
      this.makingOffer = true
      await pc.setLocalDescription()
      if (pc !== this.pc || !pc.localDescription || pc.localDescription.type !== 'offer') return
      this.deps.counters.offersSent++
      this.deps.sendSignal(this.remotePeerId, 'description', toPlain(pc.localDescription))
    } catch (e) {
      this.log(`offer failed: ${String(e)}`)
    } finally {
      this.makingOffer = false
    }
  }

  /** Отвечающий: свои дорожки — в места, созданные offer собеседника. */
  private bindLocalTracks(): void {
    const { audio, video } = this.deps.localTracks()
    for (const [kind, track] of [
      ['audio', audio],
      ['video', video],
    ] as const) {
      const t = this.transceiver(kind)
      if (!t) continue
      if (t.direction !== 'sendrecv') t.direction = 'sendrecv'
      if (t.sender.track !== track) void t.sender.replaceTrack(track).catch(() => {})
    }
  }

  private transceiver(kind: 'audio' | 'video'): RTCRtpTransceiver | null {
    if (this.closed) return null
    const pc = this.pc
    const list = pc.getTransceivers().map((t) => ({
      t,
      mid: t.mid,
      kind: t.receiver.track.kind,
      stopped: t.currentDirection === 'stopped',
    }))
    // Порядок m-строк согласованного (или согласуемого) описания — общий для обеих сторон.
    const sdp = pc.remoteDescription?.sdp ?? pc.localDescription?.sdp ?? null
    return pickTransceiver(list, sdp, kind)?.t ?? null
  }

  private afterNegotiation(): void {
    if (this.pc.signalingState !== 'stable') return
    this.deps.onNegotiated(this)
    // Перезапуск ICE на живом соединении не меняет connectionState — события не будет,
    // поэтому сверяемся сами, иначе участник так и останется «переподключается».
    if (this.state !== 'connected' && this.pc.connectionState === 'connected')
      this.onConnectionState('connected')
  }

  private onConnectionState(s: RTCPeerConnectionState): void {
    if (this.closed) return
    switch (s) {
      case 'connected':
        this.clearTimers()
        this.recreateAttempts = 0
        this.setState('connected')
        break
      case 'disconnected':
        this.setState('reconnecting')
        if (!this.graceTimer)
          this.graceTimer = setTimeout(() => {
            this.graceTimer = null
            if (this.pc.connectionState !== 'connected') this.restartIce()
          }, DISCONNECTED_GRACE_MS)
        this.armWatchdog()
        break
      case 'failed':
        this.setState('reconnecting')
        this.restartIce()
        this.armWatchdog()
        break
      default:
        break
    }
  }

  private restartIce(): void {
    if (this.closed) return
    this.deps.counters.iceRestarts++
    this.log('ICE restart')
    if (typeof this.pc.restartIce === 'function') this.pc.restartIce()
    else this.enqueue(() => this.sendOffer(this.pc))
  }

  /** Не дошли до connected за отведённое время — пересоздаём (невежливый раньше). */
  private armWatchdog(): void {
    if (this.watchdog) return
    this.watchdog = setTimeout(() => {
      this.watchdog = null
      if (this.closed || this.pc.connectionState === 'connected') return
      this.recreateAttempts++
      const pause = recreateBackoffMs(this.recreateAttempts)
      if (pause === null) {
        this.setState('failed')
        return
      }
      setTimeout(() => {
        if (this.closed || this.pc.connectionState === 'connected') return
        this.log(`recreating connection, attempt ${this.recreateAttempts}`)
        this.resetPc(true)
      }, pause)
    }, recreateAfterMs(this.polite))
  }

  private clearTimers(): void {
    if (this.graceTimer) clearTimeout(this.graceTimer)
    if (this.watchdog) clearTimeout(this.watchdog)
    this.graceTimer = null
    this.watchdog = null
  }

  private setState(s: PeerConnectionState): void {
    if (this.state === s) return
    this.state = s
    this.deps.onState(this, s)
  }

  private enqueue(fn: () => Promise<void>): void {
    this.chain = this.chain
      .then(fn)
      .catch((e: unknown) => this.log(`signal handling failed: ${String(e)}`))
  }

  private log(msg: string): void {
    this.deps.log?.(`[rtc ${this.remotePeerId.slice(0, 6)}] ${msg}`)
  }
}

function toPlain(d: RTCSessionDescription): Record<string, unknown> {
  return { type: d.type, sdp: d.sdp }
}
