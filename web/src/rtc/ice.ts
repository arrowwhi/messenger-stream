// Серверы STUN/TURN: запрос через REST и обновление до истечения `ttl`.
// Временные учётные данные TURN живут `ttl` секунд; новые соединения и перезапуски ICE
// должны брать свежие, поэтому конфигурация обновляется заранее (на 80 % срока) и
// раздаётся живым соединениям через `setConfiguration`.

import type { S } from '@/api'

export type IceConfig = S['IceConfig']
export type GetIceServers = () => Promise<IceConfig>

/** Доля `ttl`, после которой запрашиваем заново. */
const REFRESH_AT = 0.8
/** Повтор после ошибки запроса. */
const RETRY_MS = 15_000

export function toRtcIceServers(cfg: IceConfig): RTCIceServer[] {
  return cfg.ice_servers.map((s) => ({
    urls: s.urls,
    ...(s.username !== undefined ? { username: s.username } : {}),
    ...(s.credential !== undefined ? { credential: s.credential } : {}),
  }))
}

/** Через сколько мс обновлять конфигурацию с этим `ttl` (секунды). */
export function refreshDelayMs(ttlSec: number): number {
  return Math.max(5_000, Math.floor(ttlSec * 1000 * REFRESH_AT))
}

export class IceProvider {
  private current: RTCIceServer[] | null = null
  private inflight: Promise<RTCIceServer[]> | null = null
  private timer: ReturnType<typeof setTimeout> | null = null
  private listeners = new Set<(servers: RTCIceServer[]) => void>()
  private stopped = false
  lastError: unknown = null

  constructor(private readonly fetchConfig: GetIceServers) {}

  /** Текущие серверы; первый вызов запускает запрос. При ошибке — пустой список (только host). */
  get(): Promise<RTCIceServer[]> {
    if (this.current) return Promise.resolve(this.current)
    return this.load()
  }

  /** Уже полученные серверы (синхронно) — для соединения, которое нельзя отложить. */
  peek(): RTCIceServer[] {
    return this.current ?? []
  }

  /** Подписка на обновление (для `setConfiguration` у живых соединений). */
  onUpdate(fn: (servers: RTCIceServer[]) => void): () => void {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }

  start(): void {
    this.stopped = false
    void this.get()
  }

  stop(): void {
    this.stopped = true
    if (this.timer) clearTimeout(this.timer)
    this.timer = null
    this.current = null
    this.inflight = null
  }

  private load(): Promise<RTCIceServer[]> {
    if (this.inflight) return this.inflight
    this.inflight = this.fetchConfig()
      .then((cfg) => {
        const servers = toRtcIceServers(cfg)
        this.lastError = null
        this.current = servers
        this.schedule(refreshDelayMs(cfg.ttl))
        for (const fn of this.listeners) fn(servers)
        return servers
      })
      .catch((e: unknown) => {
        this.lastError = e
        this.schedule(RETRY_MS)
        return this.current ?? []
      })
      .finally(() => {
        this.inflight = null
      })
    return this.inflight
  }

  private schedule(ms: number): void {
    if (this.stopped) return
    if (this.timer) clearTimeout(this.timer)
    this.timer = setTimeout(() => {
      this.timer = null
      if (!this.stopped) void this.load()
    }, ms)
  }
}
