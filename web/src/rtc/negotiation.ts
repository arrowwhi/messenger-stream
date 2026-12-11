// Чистая логика согласования без WebRTC: роли в паре, встречные offer, очередь
// ICE-кандидатов, разбор SDP, распознавание нового соединения и переназначение
// участника после переподключения. Всё здесь покрыто юнит-тестами.

// ---------- роли ----------

const encoder = new TextEncoder()

/** Сравнение строк по байтам UTF-8 (как требует протокол): <0, 0, >0. */
export function compareBytes(a: string, b: string): number {
  const x = encoder.encode(a)
  const y = encoder.encode(b)
  const n = Math.min(x.length, y.length)
  for (let i = 0; i < n; i++) {
    const d = x[i]! - y[i]!
    if (d !== 0) return d
  }
  return x.length - y.length
}

/** «Вежливый» в паре — тот, у кого `peer_id` больше: он уступает при встречных offer. */
export function isPolite(selfPeerId: string, remotePeerId: string): boolean {
  return compareBytes(selfPeerId, remotePeerId) > 0
}

/** Встречный offer: пришёл offer, а мы сами в процессе своего (perfect negotiation). */
export function isOfferCollision(input: {
  type: RTCSdpType
  makingOffer: boolean
  signalingState: RTCSignalingState
}): boolean {
  return input.type === 'offer' && (input.makingOffer || input.signalingState !== 'stable')
}

/** Невежливый при встречных offer свой не откатывает, а чужой игнорирует. */
export function shouldIgnoreOffer(input: {
  polite: boolean
  type: RTCSdpType
  makingOffer: boolean
  signalingState: RTCSignalingState
}): boolean {
  return !input.polite && isOfferCollision(input)
}

// ---------- SDP ----------

export interface SdpOrigin {
  sessionId: string
  version: string
}

/** Строка `o=<user> <sess-id> <sess-version> IN IP4 <addr>`; у одного RTCPeerConnection sess-id постоянен. */
export function parseSdpOrigin(sdp: string): SdpOrigin | null {
  const m = /^o=\S+ (\d+) (\d+) /m.exec(sdp)
  return m ? { sessionId: m[1]!, version: m[2]! } : null
}

/** Первый `a=ice-ufrag:` — «поколение» ICE удалённой стороны (меняется при перезапуске ICE). */
export function parseIceUfrag(sdp: string): string | null {
  const m = /^a=ice-ufrag:(\S+)/m.exec(sdp)
  return m ? m[1]! : null
}

/**
 * Что делать с удалённым описанием. Если идентификатор сессии в `o=` отличается от
 * уже известного, собеседник пересоздал своё соединение: offer — пересоздать своё и
 * ответить из нового; answer — пересоздать своё и заново прислать offer (наш прежний
 * offer был адресован старому соединению собеседника).
 */
export function remoteDescriptionAction(
  knownSessionId: string | null,
  type: RTCSdpType,
  incomingSessionId: string | null,
): 'apply' | 'recreate-and-answer' | 'recreate-and-offer' {
  if (!knownSessionId || !incomingSessionId || knownSessionId === incomingSessionId) return 'apply'
  if (type === 'offer') return 'recreate-and-answer'
  if (type === 'answer') return 'recreate-and-offer'
  return 'apply'
}

/** m-строки описания по порядку: вид медиа и `a=mid:` (если есть). */
export function parseSdpMedia(sdp: string): { kind: string; mid: string | null }[] {
  const out: { kind: string; mid: string | null }[] = []
  for (const line of sdp.split(/\r?\n/)) {
    const m = /^m=(\w+)\s/.exec(line)
    if (m) {
      out.push({ kind: m[1]!, mid: null })
      continue
    }
    const mid = /^a=mid:(\S+)/.exec(line)
    const last = out[out.length - 1]
    if (mid && last && last.mid === null) last.mid = mid[1]!
  }
  return out
}

/** То, что нужно от transceiver для выбора места. */
export interface TransceiverLike {
  mid: string | null
  kind: string
  stopped: boolean
}

/**
 * Место под дорожку вида `kind`. Если описание есть — первая m-строка этого вида, у которой
 * есть живой transceiver с тем же `mid` (так места совпадают у обеих сторон, даже если в
 * соединении остались лишние transceiver после встречного пересоздания). Без описания или
 * без совпадений — первый живой transceiver этого вида (наш собственный порядок).
 */
export function pickTransceiver<T extends TransceiverLike>(
  transceivers: readonly T[],
  sdp: string | null,
  kind: 'audio' | 'video',
): T | null {
  const alive = transceivers.filter((t) => !t.stopped && t.kind === kind)
  if (sdp) {
    for (const m of parseSdpMedia(sdp)) {
      if (m.kind !== kind || m.mid === null) continue
      const t = alive.find((x) => x.mid === m.mid)
      if (t) return t
    }
  }
  return alive[0] ?? null
}

// ---------- очередь кандидатов ----------

/**
 * Кандидаты до установки удалённого описания копятся; кандидаты прежнего поколения
 * (другой `usernameFragment`) отбрасываются. Кандидат без `usernameFragment` относится к
 * текущему поколению. `null` — «кандидаты закончились» (end-of-candidates).
 */
export class CandidateQueue {
  private pending: (RTCIceCandidateInit | null)[] = []
  private ufrag: string | null = null
  private ready = false
  dropped = 0

  /** Установлено удалённое описание с этим ufrag. Возвращает накопленное, что подходит. */
  setRemote(ufrag: string | null): (RTCIceCandidateInit | null)[] {
    this.ufrag = ufrag
    this.ready = true
    const out = this.pending.filter((c) => this.accepts(c))
    this.dropped += this.pending.length - out.length
    this.pending = []
    return out
  }

  /** Сброс (новое соединение): всё накопленное — прежнего поколения. */
  reset(): void {
    this.dropped += this.pending.length
    this.pending = []
    this.ufrag = null
    this.ready = false
  }

  /** Принять кандидат: вернуть его для немедленного применения, либо null (отложен/отброшен). */
  push(
    c: RTCIceCandidateInit | null,
  ): { apply: true; candidate: RTCIceCandidateInit | null } | null {
    if (!this.ready) {
      this.pending.push(c)
      return null
    }
    if (!this.accepts(c)) {
      this.dropped++
      return null
    }
    return { apply: true, candidate: c }
  }

  get size(): number {
    return this.pending.length
  }

  private accepts(c: RTCIceCandidateInit | null): boolean {
    if (c === null || !c.usernameFragment || !this.ufrag) return true
    return c.usernameFragment === this.ufrag
  }
}

// ---------- восстановление ICE ----------

/** `disconnected` дольше этого — перезапуск ICE. */
export const DISCONNECTED_GRACE_MS = 3_000
/** Перезапуск ICE не помог за это время — пересоздание (невежливый ведёт, вежливый подстраховывает позже). */
export function recreateAfterMs(polite: boolean): number {
  return polite ? 20_000 : 10_000
}
/** Сколько раз подряд можно пересоздать соединение. */
export const MAX_RECREATE_ATTEMPTS = 5

/** Пауза перед попыткой пересоздания номер `attempt` (с 1), null — попытки кончились. */
export function recreateBackoffMs(attempt: number): number | null {
  if (attempt < 1 || attempt > MAX_RECREATE_ATTEMPTS) return null
  return attempt === 1 ? 0 : 1_000 * 2 ** (attempt - 1)
}

// ---------- переназначение после replaced ----------

/** Сколько держать соединение участника после `call.peer.left {replaced}`. */
export const REPLACEMENT_HOLD_MS = 5_000

export interface PendingReplacement {
  oldPeerId: string
  /** У гостя null: сопоставляем только по сессии SDP. */
  userId: number | null
  isGuest: boolean
  /** `o=` sess-id удалённого соединения на момент замены (null — описания ещё не было). */
  remoteSessionId: string | null
  deadline: number
}

/**
 * Удержанные после `replaced` соединения. Новый участник (тот же `user_id`) присылает
 * offer: тот же sess-id — это то же соединение собеседника после переподключения
 * сигнального канала, его переназначают на новый `peer_id`; иначе — другое устройство
 * или новая страница, старое закрывают.
 */
export class ReplacementBook {
  private items = new Map<string, PendingReplacement>()

  add(item: PendingReplacement): void {
    this.items.set(item.oldPeerId, item)
  }

  remove(oldPeerId: string): PendingReplacement | undefined {
    const it = this.items.get(oldPeerId)
    this.items.delete(oldPeerId)
    return it
  }

  has(oldPeerId: string): boolean {
    return this.items.has(oldPeerId)
  }

  get size(): number {
    return this.items.size
  }

  /** Ожидающая замена того же пользователя (для слияния плиток по `peer.joined`). */
  findByUser(userId: number): PendingReplacement | undefined {
    for (const it of this.items.values()) if (it.userId === userId) return it
    return undefined
  }

  /** Есть ли ожидающая замена, на которую может претендовать вошедший. */
  mayMatch(joined: { userId: number | null; isGuest: boolean }): boolean {
    for (const it of this.items.values()) if (sameIdentity(it, joined)) return true
    return false
  }

  /**
   * Offer от участника, у которого ещё нет соединения. Возвращает старый `peer_id`, чьё
   * соединение надо переназначить, либо null. Совпавшую и все однозначно проигравшие
   * записи того же человека снимает (их соединения надо закрыть — см. `rejected`).
   */
  matchOffer(
    offer: { userId: number | null; isGuest: boolean; sessionId: string | null },
    now: number,
  ): { matched: string | null; rejected: string[] } {
    let matched: string | null = null
    const rejected: string[] = []
    for (const it of [...this.items.values()]) {
      if (it.deadline <= now || !sameIdentity(it, offer)) continue
      if (matched === null && offer.sessionId !== null && it.remoteSessionId === offer.sessionId) {
        matched = it.oldPeerId
        this.items.delete(it.oldPeerId)
      } else if (offer.userId !== null) {
        // Тот же пользователь, но соединение другое — прежнее больше не понадобится.
        rejected.push(it.oldPeerId)
        this.items.delete(it.oldPeerId)
      }
    }
    return { matched, rejected }
  }

  /** Снять просроченные; их соединения закрыть. */
  takeExpired(now: number): PendingReplacement[] {
    const out: PendingReplacement[] = []
    for (const it of [...this.items.values()]) {
      if (it.deadline <= now) {
        out.push(it)
        this.items.delete(it.oldPeerId)
      }
    }
    return out
  }

  clear(): void {
    this.items.clear()
  }
}

function sameIdentity(
  a: { userId: number | null; isGuest: boolean },
  b: { userId: number | null; isGuest: boolean },
): boolean {
  if (a.userId !== null || b.userId !== null) return a.userId === b.userId
  return a.isGuest && b.isGuest
}
