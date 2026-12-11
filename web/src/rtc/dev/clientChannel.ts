// Клиентская сторона подставного сигнального канала: реализует SignalingChannel поверх
// любого «провода» к комнате (в памяти или BroadcastChannel). Только для разработки.

import type { AckPayload, CallSummary, ReadyPayload } from '@/api/generated/ws'
import {
  type CallClientPayload,
  type CallRequestType,
  type CallSendFrame,
  type CallServerPayload,
  type CallServerType,
  type ReadyInfo,
  type SignalingChannel,
  SignalingError,
} from '../signaling'
import type { RoomClientFrame, RoomServerFrame } from './room'

export interface Wire {
  /** Отправить кадр в комнату. */
  post(frame: RoomClientFrame): void
  /** Соединение потеряно (комната удерживает место). */
  disconnect(): void
  /** Новое соединение с комнатой. */
  reconnect(): void
  /** Идущие звонки для `ready.calls`. */
  calls(): CallSummary[]
  /** `user_id` для `ready` (у гостя null). */
  userId: number | null
}

export type DevStatus = 'idle' | 'open' | 'reconnecting'

type AnyHandler = (payload: unknown) => void

export class DevSignalingChannel implements SignalingChannel {
  online = false
  /** Задержка доставки в обе стороны, мс. */
  latencyMs = 15
  sent = 0
  received = 0

  private handlers = new Map<string, Set<AnyHandler>>()
  private readyHandlers = new Set<(r: ReadyPayload, i: ReadyInfo) => void>()
  private statusHandlers = new Set<(s: DevStatus) => void>()
  private pending = new Map<string, { resolve(a: AckPayload): void; reject(e: unknown): void }>()
  private nextId = 1
  private everOnline = false

  constructor(private readonly wire: Wire) {}

  on<T extends CallServerType>(
    type: T,
    handler: (payload: CallServerPayload<T>) => void,
  ): () => void {
    let set = this.handlers.get(type)
    if (!set) this.handlers.set(type, (set = new Set()))
    set.add(handler as AnyHandler)
    return () => set.delete(handler as AnyHandler)
  }

  /** Как у `callChannel`: без очереди, `false` — соединения нет, кадр не ушёл. */
  send(frame: CallSendFrame): boolean {
    if (!this.online) return false
    this.sent++
    const f = frame as RoomClientFrame
    this.later(() => this.wire.post(f))
    return true
  }

  request<T extends CallRequestType>(type: T, payload: CallClientPayload<T>): Promise<AckPayload> {
    if (!this.online) return Promise.reject(new Error('нет соединения'))
    const id = `r${this.nextId++}`
    return new Promise<AckPayload>((resolve, reject) => {
      this.pending.set(id, { resolve, reject })
      this.sent++
      const f = { type, id, payload } as RoomClientFrame
      this.later(() => this.wire.post(f))
    })
  }

  onReady(handler: (ready: ReadyPayload, info: ReadyInfo) => void): () => void {
    this.readyHandlers.add(handler)
    return () => this.readyHandlers.delete(handler)
  }

  status(): DevStatus {
    return this.online ? 'open' : this.everOnline ? 'reconnecting' : 'idle'
  }

  subscribeStatus(handler: (s: DevStatus) => void): () => void {
    this.statusHandlers.add(handler)
    return () => this.statusHandlers.delete(handler)
  }

  /** Кадр из комнаты. */
  receive(frame: RoomServerFrame): void {
    if (!this.online) return
    this.later(() => {
      if (!this.online) return
      this.received++
      if (frame.type === 'ack') {
        const p = this.pending.get(frame.payload.id)
        this.pending.delete(frame.payload.id)
        p?.resolve(frame.payload)
        return
      }
      if (frame.type === 'error') {
        const id = frame.payload.id
        const p = id ? this.pending.get(id) : undefined
        if (id) this.pending.delete(id)
        p?.reject(new SignalingError(frame.payload.code, frame.payload.message))
        return
      }
      for (const h of this.handlers.get(frame.type) ?? []) h(frame.payload)
    })
  }

  /** Первое подключение или восстановление после обрыва. */
  connect(): void {
    if (this.online) return
    const recovered = this.everOnline
    if (recovered) this.wire.reconnect()
    this.online = true
    this.everOnline = true
    this.later(() => {
      for (const h of this.statusHandlers) h('open')
      const ready: ReadyPayload = {
        user_id: this.wire.userId,
        peer: null,
        server_time: new Date().toISOString(),
        calls: this.wire.calls(),
        ringing: [],
      }
      for (const h of this.readyHandlers) h(ready, { recovered })
    })
  }

  /** Имитация обрыва: кадры теряются, запросы в полёте отклоняются. */
  drop(): void {
    if (!this.online) return
    this.online = false
    this.wire.disconnect()
    for (const p of this.pending.values()) p.reject(new Error('соединение потеряно'))
    this.pending.clear()
    for (const h of this.statusHandlers) h('reconnecting')
  }

  private later(fn: () => void): void {
    setTimeout(fn, this.latencyMs)
  }
}
