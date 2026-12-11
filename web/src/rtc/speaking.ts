// «Говорит» и качество связи — без AnalyserNode. Уровень берётся из того, что WebRTC уже
// считает сам: `getSynchronizationSources()` у приёмника и статистика `getStats()`.
// Здесь — чистые функции (гистерезис, оценка качества) и чтение уровней.

/** Порог входа в «говорит» (audioLevel 0..1, линейная шкала). */
export const SPEAKING_ENTER = 0.04
/** Порог выхода. */
export const SPEAKING_EXIT = 0.015
/** Сколько держать «говорит» после того, как уровень упал ниже порога выхода. */
export const SPEAKING_HOLD_MS = 400

/**
 * Гистерезис: войти — уровень ≥ enter; выйти — уровень < exit дольше hold.
 * `update` возвращает true, если флаг поменялся (в хранилище пишется только смена).
 */
export class SpeakingDetector {
  speaking = false
  private quietSince: number | null = null

  constructor(
    private readonly enter = SPEAKING_ENTER,
    private readonly exit = SPEAKING_EXIT,
    private readonly holdMs = SPEAKING_HOLD_MS,
  ) {}

  update(level: number | null, now: number): boolean {
    const l = level ?? 0
    if (!this.speaking) {
      if (l >= this.enter) {
        this.speaking = true
        this.quietSince = null
        return true
      }
      return false
    }
    if (l >= this.exit) {
      this.quietSince = null
      return false
    }
    if (this.quietSince === null) this.quietSince = now
    if (now - this.quietSince >= this.holdMs) {
      this.speaking = false
      this.quietSince = null
      return true
    }
    return false
  }

  /** Сбросить в «молчит»; true — если флаг поменялся. */
  reset(): boolean {
    const was = this.speaking
    this.speaking = false
    this.quietSince = null
    return was
  }
}

export type Quality = 'good' | 'fair' | 'poor' | 'unknown'

/** Оценка связи по задержке (RTT, мс) и потерям (% за интервал). */
export function classifyQuality(input: { rttMs: number | null; lossPct: number | null }): Quality {
  const { rttMs, lossPct } = input
  if (rttMs === null && lossPct === null) return 'unknown'
  const rtt = rttMs ?? 0
  const loss = lossPct ?? 0
  if (rtt > 500 || loss > 8) return 'poor'
  if (rtt > 250 || loss > 3) return 'fair'
  return 'good'
}

/** Потери за интервал по счётчикам входящего потока. */
export function lossPercent(
  prev: { lost: number; received: number } | null,
  cur: { lost: number; received: number },
): number | null {
  if (!prev) return null
  const lost = cur.lost - prev.lost
  const recv = cur.received - prev.received
  const total = lost + recv
  if (total <= 0) return null
  return Math.max(0, (lost / total) * 100)
}

/**
 * Уровень удалённого голоса: `getSynchronizationSources()` (Chrome, Safari, Firefox).
 * null — источника нет (тогда уровень берётся из `inbound-rtp.audioLevel` раз в 2 с).
 */
export function receiverLevel(receiver: RTCRtpReceiver): number | null {
  if (typeof receiver.getSynchronizationSources !== 'function') return null
  const src = receiver.getSynchronizationSources()[0]
  if (!src || typeof src.audioLevel !== 'number') return null
  // Источник «протухает» через 10 с: если пакетов давно нет (DTX, выключен микрофон) — тишина.
  if (performance.now() - src.timestamp > 1_000) return 0
  return src.audioLevel
}

export interface LinkStatsSample {
  rttMs: number | null
  audioIn: { lost: number; received: number } | null
  /** Уровень входящего звука из статистики (запасной путь). */
  inboundLevel: number | null
  /** Уровень своего микрофона (`media-source`), если браузер его даёт. */
  outboundLevel: number | null
}

/** Разобрать `getStats()` одного соединения. */
export function readLinkStats(report: RTCStatsReport): LinkStatsSample {
  let rttMs: number | null = null
  let audioIn: LinkStatsSample['audioIn'] = null
  let inboundLevel: number | null = null
  let outboundLevel: number | null = null
  report.forEach((s: Record<string, unknown>) => {
    if (s.type === 'candidate-pair' && s.nominated && s.state === 'succeeded') {
      if (typeof s.currentRoundTripTime === 'number') rttMs = s.currentRoundTripTime * 1000
    } else if (s.type === 'inbound-rtp' && s.kind === 'audio') {
      audioIn = {
        lost: typeof s.packetsLost === 'number' ? s.packetsLost : 0,
        received: typeof s.packetsReceived === 'number' ? s.packetsReceived : 0,
      }
      if (typeof s.audioLevel === 'number') inboundLevel = s.audioLevel
    } else if (s.type === 'media-source' && s.kind === 'audio') {
      if (typeof s.audioLevel === 'number') outboundLevel = s.audioLevel
    }
  })
  return { rttMs, audioIn, inboundLevel, outboundLevel }
}
