// Очередь исходящих `call.signal` по адресатам (PROTOCOL §6). Сигнал уходит командой с `id`
// и ждёт `ack`; на `error {rate_limited}` (очередь адресата на сервере почти полна) тот же
// сигнал повторяется с паузой. К одному адресату в полёте не больше одного сигнала: следующий
// не обгоняет неподтверждённый, иначе описание и кандидаты могли бы прийти не по порядку.

import type { SignalKind } from '@/api/generated/ws'
import { signalingErrorCode } from './signaling'

export interface QueuedSignal {
  callId: string
  to: string
  kind: SignalKind
  data: Record<string, unknown> | null
}

/** Паузы перед повторами после `rate_limited`, мс; их число — предел повторов. */
export const SIGNAL_RETRY_DELAYS_MS: readonly number[] = [100, 200, 400, 800, 1600, 3200]

export interface SignalQueueDeps {
  /** Отправить `call.signal` с `id`; resolve — `ack`, reject — ошибка с `code` или обрыв. */
  send(signal: QueuedSignal): Promise<unknown>
  retryDelaysMs?: readonly number[]
  /** Сигнал получил `rate_limited` и уйдёт повторно через `delayMs`. */
  onRetry?(signal: QueuedSignal, attempt: number, delayMs: number): void
  /** Сигнал не доставлен (ошибка, обрыв, таймаут) — он пропущен, очередь идёт дальше. */
  onDropped?(signal: QueuedSignal, code: string | null): void
  /**
   * Повторы после `rate_limited` исчерпаны: очередь адресата сброшена. Согласование с ним
   * надо восполнить (новый offer).
   */
  onGiveUp?(to: string): void
  log?(msg: string): void
}

interface PeerQueue {
  items: QueuedSignal[]
  inFlight: boolean
  attempt: number
  timer: ReturnType<typeof setTimeout> | null
}

export class SignalQueue {
  private readonly peers = new Map<string, PeerQueue>()
  private readonly delays: readonly number[]

  constructor(private readonly deps: SignalQueueDeps) {
    this.delays = deps.retryDelaysMs ?? SIGNAL_RETRY_DELAYS_MS
  }

  /** Поставить сигнал в очередь адресата; уходит сразу, если перед ним никого нет. */
  enqueue(signal: QueuedSignal): void {
    let q = this.peers.get(signal.to)
    if (!q) {
      q = { items: [], inFlight: false, attempt: 0, timer: null }
      this.peers.set(signal.to, q)
    }
    q.items.push(signal)
    this.pump(signal.to, q)
  }

  /** Неотправленных и неподтверждённых сигналов к адресату. */
  pending(to: string): number {
    return this.peers.get(to)?.items.length ?? 0
  }

  /** Сбросить очередь адресата (он ушёл, соединение закрыто или переназначено). */
  drop(to: string): void {
    const q = this.peers.get(to)
    if (!q) return
    if (q.timer) clearTimeout(q.timer)
    this.peers.delete(to)
  }

  /** Сбросить всё (выход из звонка, смена своего `peer_id`). */
  reset(): void {
    for (const to of [...this.peers.keys()]) this.drop(to)
  }

  private pump(to: string, q: PeerQueue): void {
    if (q.inFlight || q.timer || this.peers.get(to) !== q) return
    const head = q.items[0]
    if (!head) {
      this.peers.delete(to)
      return
    }
    q.inFlight = true
    this.deps.send(head).then(
      () => {
        if (this.peers.get(to) !== q) return
        q.inFlight = false
        q.items.shift()
        q.attempt = 0
        this.pump(to, q)
      },
      (e: unknown) => {
        if (this.peers.get(to) !== q) return
        q.inFlight = false
        const code = signalingErrorCode(e)
        if (code === 'rate_limited') {
          const delay = this.delays[q.attempt]
          if (delay === undefined) {
            this.deps.log?.(`signal to ${to}: retries exhausted, dropping ${q.items.length}`)
            this.drop(to)
            this.deps.onGiveUp?.(to)
            return
          }
          q.attempt++
          this.deps.onRetry?.(head, q.attempt, delay)
          q.timer = setTimeout(() => {
            q.timer = null
            this.pump(to, q)
          }, delay)
          return
        }
        q.items.shift()
        q.attempt = 0
        this.deps.onDropped?.(head, code)
        this.pump(to, q)
      },
    )
  }
}
