// Адаптер «движок звонка (`@/rtc`) + канал `call.*` → CallController экранов».
//
// Снимок собирается из хранилища движка и небольшого собственного состояния адаптера
// (личный вызов, принятие входящего, чат звонка, гостевая ссылка, итог без движка) и
// мемоизируется: пока ничего не менялось, getSnapshot() отдаёт ту же ссылку (reuse.ts).
// Входящие вызовы (D2) — отдельный IncomingCallController из того же объекта: принятие
// вызова меняет и состояние звонка. Памятка — web/src/rtc/README.md, «Подключение (Ф11)».

import type {
  CallChatMessage,
  CallEndReason as ServerEndReason,
  CallRingPayload,
  CallState,
  ReadyPayload,
} from '@/api/generated/ws'
import type { CallEngine, CallEngineEvent, CallStoreState } from '@/rtc'
import type { CallChannel } from '@/ws'
import type {
  CallActions,
  CallChatMessageView,
  CallController,
  CallEndReason,
  CallEvent,
  CallJoinTarget,
  CallPhase,
  CallSnapshot,
  IncomingCallController,
  IncomingCallView,
} from '../model/types'
import {
  chatMessageView,
  engineEndReason,
  micStatus,
  participantViews,
  serverEndReason,
} from './mapping'
import { reuse } from './reuse'
import type { SignalingGate } from './signalingGate'

/**
 * Что адаптеру нужно от канала: `callChannel` из `@/ws` (и для пользователя, и для гостя —
 * у гостя тот же клиент после `ws.connectGuest`). В тестах — подделка той же формы.
 */
export type CallControllerChannel = Pick<CallChannel, 'on' | 'onReady' | 'request'>

/** Гостевая ссылка по REST (`api.calls.guestLink`); гостю — null. */
export interface GuestLinkApi {
  create(chatId: number): Promise<{ url: string }>
  revoke(chatId: number): Promise<unknown>
}

/** Сведения о чате для шапки звонка: название и вид. */
export interface ChatInfo {
  title: string
  kind: 'direct' | 'group'
}

export interface CallControllerDeps {
  engine: CallEngine
  channel: CallControllerChannel
  /** null — гость: ссылки нет. */
  guestLinks: GuestLinkApi | null
  /** Название и вид чата (из стора чатов); null — неизвестен (у гостя — всегда). */
  resolveChat?(chatId: number): ChatInfo | null
  /** Подписка на изменения источника resolveChat (переименовали группу). */
  subscribeChats?(listener: () => void): () => void
  /** Вести входящие вызовы (у гостя их нет). По умолчанию true. */
  incoming?: boolean
  /**
   * Входящие, пришедшие до создания адаптера (модуль звонка грузится после входа и
   * первого `ready`): список и смещение часов сервера, мс (server_time − Date.now()).
   */
  initialRinging?: { ringing: CallRingPayload[]; serverOffsetMs: number }
  /** Часы (тесты); по умолчанию Date.now. */
  now?(): number
  /** Входящий принят или отклонён этой вкладкой (буфер ранних вызовов его забывает). */
  onRingAnswered?(callId: string): void
  /**
   * Фильтр канала движка (`gateSignaling`): адаптер отсекает им `call.state` отменённых
   * вызовов, чтобы движок не подхватывал их и не просил микрофон. Без него снимок всё равно
   * не показывает такой звонок, а движок из него выходит.
   */
  signalingGate?: Pick<SignalingGate, 'setFilter'>
}

export interface CallControllerHandle extends CallController {
  /** Входящие вызовы; null, если адаптер создан без них (гость). */
  readonly incoming: IncomingCallController | null
  /** Отписаться от канала, движка и таймеров. Движок закрывает его владелец. */
  dispose(): void
}

/** Сколько ждать call.state после принятого входящего, мс. */
const ACCEPT_TIMEOUT_MS = 15_000
/** Сколько отменённых call_id помнить. */
const CANCELLED_LIMIT = 20
/** Чат звонка хранит последние сообщения (PROTOCOL.md §9). */
const CHAT_LIMIT = 200

const ENGINE_BUSY: ReadonlySet<CallStoreState['phase']> = new Set([
  'preparing',
  'joining',
  'active',
  'reconnecting',
])

interface PendingChat {
  clientId: string
  text: string
  sentAt: string
  status: 'sending' | 'sent' | 'failed'
}

export function createCallController(deps: CallControllerDeps): CallControllerHandle {
  return new Adapter(deps)
}

function errorMessage(e: unknown, fallback: string): string {
  if (typeof e === 'object' && e !== null && 'message' in e) {
    const m = (e as { message: unknown }).message
    if (typeof m === 'string' && m !== '' && /[а-яё]/i.test(m)) return m
  }
  return fallback
}

function errorCode(e: unknown): string | null {
  if (typeof e === 'object' && e !== null && 'code' in e) {
    const c = (e as { code: unknown }).code
    return typeof c === 'string' ? c : null
  }
  return null
}

function newClientId(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) return crypto.randomUUID()
  return `c-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

const noop = () => undefined

class Adapter implements CallControllerHandle {
  readonly actions: CallActions
  readonly incoming: IncomingCallController | null

  private readonly engine: CallEngine
  private readonly ch: CallControllerChannel
  private readonly deps: CallControllerDeps
  private readonly listeners = new Set<() => void>()
  private readonly eventListeners = new Set<(e: CallEvent) => void>()
  private readonly unsubs: (() => void)[] = []
  private disposed = false

  // ——— Собственное состояние адаптера ———
  /** Чат текущего (или последнего) звонка. */
  private chatId: number | null = null
  private kindHint: 'direct' | 'group' | null = null
  /** Название из call.state (у гостя — единственный источник). */
  private stateTitle: string | null = null
  /** Исходящий личный вызов ещё не принят — фаза `ringing`. */
  private outgoing: { chatId: number; callId: string | null; cancelled: boolean } | null = null
  /** Принятый входящий: ждём call.state нового звонка. */
  private accepting: {
    callId: string
    chatId: number
    timer: ReturnType<typeof setTimeout>
  } | null = null
  /** Итог, который движок не видел (вызов закончился до входа, отменён, занят). */
  private localEnd: { reason: CallEndReason; callId: string | null } | null = null
  /**
   * Состояние движка относится к прошлому звонку: начат новый вызов или принят входящий,
   * а движок ещё в `idle / ended / failed`. Пока так, движок показывается как `idle`.
   */
  private engineStale = false
  /** Отменённые личные вызовы: их call.state не показываем и движку не отдаём. */
  private cancelled = new Set<string>()
  /**
   * Вызовы, отменённые до ack: их call_id ещё неизвестен. Запись живёт до первого из
   * ответов (ack или call.state этого вызова) — новая попытка её не снимает.
   */
  private pendingCancels: { chatId: number; attempt: object }[] = []

  // Чат звонка и гостевая ссылка — по `call_id`.
  private roomCallId: string | null = null
  private ownPeerIds = new Set<string>()
  private chatServer: CallChatMessage[] = []
  private chatPending: PendingChat[] = []
  private chatViews: CallChatMessageView[] = []
  private guestLink: { url: string } | null = null
  private guestLinkBusy = false

  // Входящие.
  private ringing = new Map<string, IncomingCallView>()
  private ringTimers = new Map<string, ReturnType<typeof setTimeout>>()
  private serverOffsetMs = 0
  private incomingSnap: IncomingCallView | null = null
  private readonly incomingListeners = new Set<() => void>()

  private snap: CallSnapshot

  constructor(deps: CallControllerDeps) {
    this.deps = deps
    this.engine = deps.engine
    this.ch = deps.channel
    this.snap = this.build()

    deps.signalingGate?.setFilter((st) => this.isCancelledState(st))
    const ch = this.ch
    this.unsubs.push(
      this.engine.store.subscribe((st, prev) => this.onEngineState(st, prev)),
      this.engine.onEvent((e) => this.onEngineEvent(e)),
      ch.on('call.state', (p) => this.onCallState(p)),
      ch.on('call.ended', (p) => this.onCallEnded(p.call_id, p.chat_id, p.reason)),
      ch.on('call.chat', (p) => this.onChat(p.call_id, p.message)),
      ch.on('call.guest_link', (p) => {
        if (p.call_id !== this.roomCallId) return
        this.guestLink = p.link ? { url: p.link.url } : null
        this.changed()
      }),
      ch.on('call.peer.joined', (p) => {
        // Звонящему: вызываемый принял — дальше обычный звонок.
        if (this.outgoing && p.call_id === this.outgoing.callId) {
          this.outgoing = null
          this.changed()
        }
      }),
    )
    if (deps.subscribeChats) this.unsubs.push(deps.subscribeChats(() => this.changed()))

    if (deps.incoming !== false) {
      this.unsubs.push(
        ch.on('call.ring', (p) => this.addRing(p)),
        ch.onReady((ready) => this.onReady(ready)),
      )
      if (deps.initialRinging) {
        this.serverOffsetMs = deps.initialRinging.serverOffsetMs
        for (const r of deps.initialRinging.ringing) this.addRing(r, false)
        this.incomingChanged()
      }
      this.incoming = {
        getSnapshot: () => this.incomingSnap,
        subscribe: (listener) => {
          this.incomingListeners.add(listener)
          return () => this.incomingListeners.delete(listener)
        },
        accept: (callId) => this.accept(callId),
        decline: (callId) => this.decline(callId),
      }
    } else {
      this.incoming = null
    }

    this.actions = this.makeActions()
  }

  // =================== CallController ===================

  getSnapshot = (): CallSnapshot => this.snap

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  onEvent = (listener: (e: CallEvent) => void): (() => void) => {
    this.eventListeners.add(listener)
    return () => this.eventListeners.delete(listener)
  }

  dispose(): void {
    if (this.disposed) return
    this.disposed = true
    for (const off of this.unsubs.splice(0)) off()
    this.deps.signalingGate?.setFilter(null)
    for (const t of this.ringTimers.values()) clearTimeout(t)
    this.ringTimers.clear()
    if (this.accepting) clearTimeout(this.accepting.timer)
    this.listeners.clear()
    this.eventListeners.clear()
    this.incomingListeners.clear()
  }

  // =================== действия ===================

  private makeActions(): CallActions {
    const e = this.engine
    const quiet = (p: Promise<unknown>) => void p.catch(noop)
    return {
      join: (target, opts) => this.join(target, opts),
      leave: () => this.leave(),
      retry: () => {
        this.localEnd = null
        this.engineStale = false
        quiet(e.rejoin())
        this.changed()
      },
      toggleMic: () => e.setMuted(!e.store.getState().mic.muted),
      retryMicPermission: () => quiet(e.retryMic()),
      selectMic: (id) => quiet(e.setInputDevice(id)),
      selectSpeaker: (id) => quiet(e.setOutputDevice(id)),
      startScreenShare: () => quiet(e.startScreenShare()),
      stopScreenShare: () => e.stopScreenShare(),
      sendChatMessage: (text) => this.sendChat(text),
      createGuestLink: () => this.guestLinkOp('create'),
      revokeGuestLink: () => this.guestLinkOp('revoke'),
      resumeAudio: () => quiet(e.resumeAudio()),
      invite: (chatId) => this.invite(chatId),
      cancelInvite: () => this.cancelInvite(),
    }
  }

  /** Синхронно из жеста: engine.join сам вызывает getUserMedia без await. */
  private join(target: CallJoinTarget, opts?: { withoutMic?: boolean }): void {
    this.clearAttempt()
    if ('chatId' in target) {
      this.chatId = target.chatId
      this.kindHint = this.deps.resolveChat?.(target.chatId)?.kind ?? 'group'
    }
    void this.engine.join(target, opts).catch(noop)
    this.changed()
  }

  private leave(): void {
    if (this.outgoing) {
      this.cancelInvite()
      return
    }
    if (this.accepting) {
      clearTimeout(this.accepting.timer)
      this.accepting = null
    }
    void this.engine.leave().catch(noop)
    this.changed()
  }

  /** Личный вызов: `call.invite`, фаза `ringing` до принятия или итога. */
  private invite(chatId: number): void {
    if (this.outgoing || this.accepting) return
    if (ENGINE_BUSY.has(this.engine.store.getState().phase)) return
    this.clearAttempt()
    this.engineStale = true
    this.chatId = chatId
    this.kindHint = 'direct'
    const attempt = { chatId, callId: null as string | null, cancelled: false }
    this.outgoing = attempt
    this.changed()
    this.ch.request('call.invite', { chat_id: chatId }).then(
      (ack) => {
        this.dropPendingCancel(attempt)
        if (!ack.call_id) return
        if (attempt.cancelled) {
          // Отменили, пока ждали ack: вызов уже создан — отменяем его на сервере.
          this.markCancelled(ack.call_id)
          return
        }
        if (this.outgoing === attempt && attempt.callId === null) {
          attempt.callId = ack.call_id
          this.changed()
        }
      },
      (err: unknown) => {
        this.dropPendingCancel(attempt)
        if (this.outgoing !== attempt) return
        this.outgoing = null
        this.changed()
        this.emit({
          type: 'error',
          message:
            errorCode(err) === 'busy'
              ? 'Сейчас позвонить нельзя: уже идёт вызов или звонок'
              : errorMessage(err, 'Не удалось позвонить'),
        })
      },
    )
  }

  private cancelInvite(): void {
    const attempt = this.outgoing
    if (!attempt) return
    attempt.cancelled = true
    this.outgoing = null
    this.localEnd = { reason: 'cancelled', callId: attempt.callId }
    if (attempt.callId) this.markCancelled(attempt.callId)
    else this.pendingCancels.push({ chatId: attempt.chatId, attempt })
    this.changed()
  }

  private dropPendingCancel(attempt: object): void {
    this.pendingCancels = this.pendingCancels.filter((p) => p.attempt !== attempt)
  }

  /** Вызов отменён: запомнить call_id, привязать к нему итог и отменить на сервере (раз). */
  private markCancelled(callId: string): void {
    if (this.cancelled.has(callId)) return
    this.rememberCancelled(callId)
    if (this.localEnd?.reason === 'cancelled' && this.localEnd.callId === null) {
      this.localEnd = { reason: 'cancelled', callId }
    }
    this.sendCancel(callId)
  }

  private rememberCancelled(callId: string): void {
    this.cancelled.add(callId)
    if (this.cancelled.size > CANCELLED_LIMIT) {
      this.cancelled.delete(this.cancelled.values().next().value!)
    }
  }

  /**
   * `call.state` отменённого вызова. Пока ack не пришёл, call_id неизвестен — тогда это
   * ещё звонящий `call.state` того чата, где отменили.
   */
  private isCancelledState(st: CallState): boolean {
    return (
      this.cancelled.has(st.call_id) ||
      (st.state === 'ringing' && this.pendingCancels.some((p) => p.chatId === st.chat_id))
    )
  }

  /** Движок всё же оказался в отменённом звонке (без фильтра канала) — выходим. */
  private leaveCancelledEngineCall(): void {
    const st = this.engine.store.getState()
    if (st.callId !== null && this.cancelled.has(st.callId) && ENGINE_BUSY.has(st.phase)) {
      void this.engine.leave().catch(noop)
    }
  }

  private sendCancel(callId: string): void {
    const done = () => {
      // call.ended {cancelled} закроет звонок движка; если он потерялся — выходим сами.
      const st = this.engine.store.getState()
      if (st.callId === callId && st.phase !== 'ended' && st.phase !== 'idle') {
        void this.engine.leave().catch(noop)
      }
    }
    this.ch.request('call.cancel', { call_id: callId }).then(done, () => {
      // Отменить не вышло (вызов уже принят — гонка с call.accept): call.state этого звонка
      // до движка не доходит, поэтому место звонящего освобождаем явно.
      this.ch.request('call.leave', { call_id: callId }).catch(noop)
      done()
    })
  }

  /** Принять входящий синхронно из нажатия; поверх текущего звонка — сервер его закроет. */
  private accept(callId: string): void {
    const view = this.ringing.get(callId)
    if (!view) return
    this.removeRing(callId)
    this.deps.onRingAnswered?.(callId)
    this.clearAttempt()
    const st = this.engine.store.getState()
    if (!ENGINE_BUSY.has(st.phase)) this.engineStale = true
    this.chatId = view.chatId
    this.kindHint = 'direct'
    const timer = setTimeout(() => {
      if (this.accepting?.callId !== callId) return
      this.accepting = null
      this.changed()
    }, ACCEPT_TIMEOUT_MS)
    this.accepting = { callId, chatId: view.chatId, timer }
    this.changed()
    this.ch.request('call.accept', { call_id: callId }).catch((err: unknown) => {
      if (this.accepting?.callId !== callId) return
      clearTimeout(this.accepting.timer)
      this.accepting = null
      this.changed()
      this.emit({
        type: 'error',
        message:
          errorCode(err) === 'call_ended'
            ? 'Вызов уже завершён'
            : errorMessage(err, 'Не удалось принять вызов'),
      })
    })
  }

  private decline(callId: string): void {
    if (!this.ringing.has(callId)) return
    this.removeRing(callId)
    this.deps.onRingAnswered?.(callId)
    this.ch.request('call.decline', { call_id: callId }).catch(noop)
  }

  /** Новая попытка (вход, вызов, принятие): прежние итоги и ожидания больше не нужны. */
  private clearAttempt(): void {
    this.localEnd = null
    this.engineStale = false
    if (this.outgoing) {
      this.outgoing.cancelled = true
      this.outgoing = null
    }
    if (this.accepting) {
      clearTimeout(this.accepting.timer)
      this.accepting = null
    }
  }

  // ——— чат звонка ———

  private sendChat(text: string): void {
    const trimmed = text.trim()
    const st = this.engine.store.getState()
    const callId = st.callId
    if (trimmed === '' || !callId || st.phase === 'ended' || st.phase === 'idle') return
    const pending: PendingChat = {
      clientId: newClientId(),
      text: trimmed,
      sentAt: new Date().toISOString(),
      status: 'sending',
    }
    this.chatPending = [...this.chatPending, pending]
    this.rebuildChat()
    this.ch
      .request('call.chat.send', { call_id: callId, client_id: pending.clientId, text: trimmed })
      .then(
        () => this.setPending(pending.clientId, 'sent'),
        () => this.setPending(pending.clientId, 'failed'),
      )
  }

  private setPending(clientId: string, status: 'sent' | 'failed'): void {
    let touched = false
    this.chatPending = this.chatPending.map((p) => {
      // Помеченное failed после переподключения ответ старого места не воскрешает.
      if (p.clientId !== clientId || p.status !== 'sending') return p
      touched = true
      return { ...p, status }
    })
    if (touched) this.rebuildChat()
  }

  private onChat(callId: string, m: CallChatMessage): void {
    if (callId !== this.roomCallId) return
    const own = this.ownPeerIds.has(m.peer_id)
    if (own && m.kind === 'text') {
      // Эхо своего сообщения: снимаем самое раннее неподтверждённое с тем же текстом.
      const match = this.chatPending.find((p) => p.status !== 'failed' && p.text === m.text)
      if (match) this.chatPending = this.chatPending.filter((p) => p !== match)
    }
    this.chatServer = [...this.chatServer, m].slice(-CHAT_LIMIT)
    this.rebuildChat()
  }

  private rebuildChat(): void {
    const views = [
      ...this.chatServer.map((m) => chatMessageView(m, this.ownPeerIds.has(m.peer_id))),
      ...this.chatPending.map((p): CallChatMessageView => {
        const self = this.engine.store.getState().participants.find((x) => x.isSelf)
        return {
          id: p.clientId,
          kind: 'text',
          event: null,
          peerId: self?.peerId ?? '',
          name: self?.name ?? '',
          isGuest: self?.isGuest ?? false,
          isSelf: true,
          text: p.text,
          sentAt: p.sentAt,
          status: p.status,
        }
      }),
    ]
    this.chatViews = reuse(this.chatViews, views)
    this.changed()
  }

  // ——— гостевая ссылка ———

  private guestLinkOp(op: 'create' | 'revoke'): void {
    const links = this.deps.guestLinks
    const snap = this.snap
    if (!links || this.guestLinkBusy || snap.kind !== 'group' || snap.self.isGuest) return
    if (snap.chatId === null || snap.phase === 'ended' || snap.phase === 'idle') return
    if (op === 'create' && this.guestLink) return
    if (op === 'revoke' && !this.guestLink) return
    const callId = this.roomCallId
    this.guestLinkBusy = true
    this.changed()
    const request = op === 'create' ? links.create(snap.chatId) : links.revoke(snap.chatId)
    request.then(
      (res) => {
        this.guestLinkBusy = false
        if (callId === this.roomCallId) {
          if (op === 'create') this.guestLink = { url: (res as { url: string }).url }
          else this.guestLink = null
        }
        this.changed()
        if (op === 'revoke') this.emit({ type: 'guest_link_revoked' })
      },
      (err: unknown) => {
        this.guestLinkBusy = false
        this.changed()
        this.emit({
          type: 'error',
          message: errorMessage(
            err,
            op === 'create' ? 'Не удалось создать ссылку' : 'Не удалось отозвать ссылку',
          ),
        })
      },
    )
  }

  // =================== кадры канала ===================

  private onCallState(st: CallState): void {
    if (this.isCancelledState(st)) {
      // Отменённый вызов: call_id узнали раньше ack — отменяем на сервере, звонок не показываем.
      if (!this.cancelled.has(st.call_id)) {
        // Самый ранний отменённый вызов этого чата — сервер отвечает по порядку команд.
        const i = this.pendingCancels.findIndex((p) => p.chatId === st.chat_id)
        if (i >= 0) this.pendingCancels.splice(i, 1)
        this.markCancelled(st.call_id)
      }
      this.leaveCancelledEngineCall()
      this.changed()
      return
    }
    this.chatId = st.chat_id
    this.kindHint = st.kind
    this.stateTitle = st.title
    if (this.outgoing) {
      if (this.outgoing.callId === null && st.chat_id === this.outgoing.chatId) {
        this.outgoing.callId = st.call_id
      }
      if (st.call_id === this.outgoing.callId && st.state === 'active') this.outgoing = null
    }
    if (st.call_id !== this.roomCallId) {
      // Другой звонок: чат, ссылка и свои места — с чистого листа.
      this.roomCallId = st.call_id
      this.ownPeerIds = new Set()
      this.chatServer = []
      this.chatPending = []
      this.guestLink = null
      this.guestLinkBusy = false
    } else {
      // Повторный вход в тот же звонок: подтверждённое уже есть в истории call.state, а
      // неподтверждённое — неотправленное, молча не повторяем (PROTOCOL.md §9).
      this.chatPending = this.chatPending
        .filter((p) => p.status !== 'sent')
        .map((p) => (p.status === 'sending' ? { ...p, status: 'failed' } : p))
    }
    this.ownPeerIds.add(st.self_peer_id)
    this.chatServer = st.chat.slice(-CHAT_LIMIT)
    const self = st.peers.find((p) => p.peer_id === st.self_peer_id)
    this.guestLink =
      st.kind === 'group' && !self?.is_guest && st.guest_link ? { url: st.guest_link.url } : null
    this.rebuildChat()
  }

  private onCallEnded(callId: string, chatId: number, reason: ServerEndReason): void {
    const wasRing = this.ringing.has(callId)
    if (wasRing) {
      // Входящий снят (в т. ч. answered_elsewhere / declined_elsewhere) — карточка тихо исчезает.
      this.removeRing(callId)
    }
    // Ответ на call.invite приходит последним (PROTOCOL.md §1): `call.ended {busy}` — раньше
    // `ack {call_id}`. Пока call_id вызова неизвестен, свой вызов узнаём по чату (входящий из
    // того же чата — не он). Сервер отвечает по порядку команд, поэтому раньше — вызов,
    // отменённый до ack, и только потом текущий.
    const byChat = !wasRing && !this.cancelled.has(callId)
    const pending = byChat ? this.pendingCancels.findIndex((p) => p.chatId === chatId) : -1
    if (pending >= 0) {
      // Отменённый до ack вызов уже закончился: по ack отменять нечего.
      this.pendingCancels.splice(pending, 1)
      this.rememberCancelled(callId)
      return
    }
    const out = this.outgoing
    if (
      out &&
      (out.callId === callId || (byChat && out.callId === null && out.chatId === chatId))
    ) {
      // Запоздалый ack этого вызова его не воскрешает: outgoing уже не эта попытка.
      out.callId = callId
      this.outgoing = null
      this.localEnd = { reason: serverEndReason(reason), callId }
      this.changed()
      return
    }
    if (this.accepting && this.accepting.callId === callId) {
      clearTimeout(this.accepting.timer)
      this.accepting = null
      this.localEnd = { reason: serverEndReason(reason), callId }
      this.changed()
    }
  }

  private onReady(ready: ReadyPayload): void {
    // Полный список входящих при каждом ready; звонки (ready.calls) смотрит движок сам.
    this.serverOffsetMs = Date.parse(ready.server_time) - this.now()
    const ids = new Set(ready.ringing.map((r) => r.call_id))
    for (const id of [...this.ringing.keys()]) if (!ids.has(id)) this.removeRing(id, false)
    for (const r of ready.ringing) this.addRing(r, false)
    this.incomingChanged()
    // Неотвеченный исходящий в ready.calls не попадает никогда (PROTOCOL.md §2, §4): в него
    // возвращается движок тем же `call.join {chat_id}`, а закончился ли вызов — скажет ответ
    // (`call.state` или `error`, движок тогда завершает звонок). Сами снимаем вызов, только
    // если движок не в нём: тогда вернуть его некому.
    const out = this.outgoing
    const es = this.engine.store.getState()
    if (
      out?.callId &&
      !ready.calls.some((c) => c.call_id === out.callId) &&
      !(es.callId === out.callId && ENGINE_BUSY.has(es.phase))
    ) {
      this.outgoing = null
      this.changed()
    }
  }

  // =================== входящие ===================

  private addRing(r: CallRingPayload, notify = true): void {
    if (this.accepting?.callId === r.call_id) return
    const left = Date.parse(r.expires_at) - (this.now() + this.serverOffsetMs)
    if (!(left > 0)) return
    const prev = this.ringing.get(r.call_id)
    const view: IncomingCallView = {
      callId: r.call_id,
      chatId: r.chat_id,
      from: { userId: r.from.id, name: r.from.name },
      expiresAt: r.expires_at,
    }
    this.ringing.set(r.call_id, prev ? reuse(prev, view) : view)
    const old = this.ringTimers.get(r.call_id)
    if (old) clearTimeout(old)
    this.ringTimers.set(
      r.call_id,
      setTimeout(() => this.removeRing(r.call_id), left),
    )
    if (notify) this.incomingChanged()
  }

  private removeRing(callId: string, notify = true): void {
    const t = this.ringTimers.get(callId)
    if (t) clearTimeout(t)
    this.ringTimers.delete(callId)
    if (this.ringing.delete(callId) && notify) this.incomingChanged()
  }

  private incomingChanged(): void {
    const first = this.ringing.values().next()
    const next = first.done ? null : first.value
    if (next === this.incomingSnap) return
    this.incomingSnap = next
    for (const l of [...this.incomingListeners]) l()
  }

  // =================== движок ===================

  private onEngineState(st: CallStoreState, prev: CallStoreState): void {
    if (st.callId !== null && this.cancelled.has(st.callId)) {
      // Движок подхватил отменённый вызов: итог «отменён» остаётся, из звонка выходим.
      if (ENGINE_BUSY.has(st.phase)) this.leaveCancelledEngineCall()
      this.changed()
      return
    }
    if (st.phase !== prev.phase && ENGINE_BUSY.has(st.phase)) {
      // Движок вошёл в звонок (свой вход или подхваченный call.state) — его состояние актуально.
      this.engineStale = false
    }
    // Итог без движка уступает другому звонку движка. Пока callId нет (подхваченный
    // call.state), неизвестно, тот ли это звонок, — ждём его.
    if (
      this.localEnd &&
      ENGINE_BUSY.has(st.phase) &&
      st.callId !== null &&
      st.callId !== prev.callId &&
      st.callId !== this.localEnd.callId
    ) {
      this.localEnd = null
    }
    if (this.accepting && st.callId === this.accepting.callId && ENGINE_BUSY.has(st.phase)) {
      clearTimeout(this.accepting.timer)
      this.accepting = null
    }
    if (
      this.outgoing &&
      st.callId !== null &&
      st.callId === this.outgoing.callId &&
      (st.phase === 'ended' || st.phase === 'failed')
    ) {
      // Звонок вызова закончился у движка (итог — из serverEndReason).
      this.outgoing = null
    }
    if (st.selfPeerId && st.callId === this.roomCallId) this.ownPeerIds.add(st.selfPeerId)
    this.changed()
  }

  private onEngineEvent(e: CallEngineEvent): void {
    switch (e.type) {
      case 'peer_joined':
      case 'peer_left':
      case 'peer_lost':
        this.emit({ type: e.type, peerName: e.name })
        return
      case 'mic_device_lost':
        this.emit({ type: 'mic_device_lost' })
        return
      case 'screen_busy': {
        const st = this.engine.store.getState()
        const sharer = st.participants.find((p) => p.peerId === st.screen.sharerPeerId)
        this.emit({ type: 'screen_busy', peerName: sharer?.name })
        return
      }
      case 'error':
        this.emit({ type: 'error', message: e.message })
        return
    }
  }

  // =================== снимок ===================

  private changed(): void {
    if (this.disposed) return
    const next = reuse(this.snap, this.build())
    if (next === this.snap) return
    this.snap = next
    for (const l of [...this.listeners]) l()
  }

  private emit(e: CallEvent): void {
    for (const l of [...this.eventListeners]) {
      try {
        l(e)
      } catch (err) {
        console.error('call event listener failed', err)
      }
    }
  }

  private now(): number {
    return this.deps.now?.() ?? Date.now()
  }

  private build(): CallSnapshot {
    const es = this.engine.store.getState()
    const info = this.chatId !== null ? (this.deps.resolveChat?.(this.chatId) ?? null) : null
    const title = info?.title ?? this.stateTitle
    const speaker = {
      supported: es.output.supported,
      devices: es.output.devices.map((d) => ({ id: d.id, label: d.label })),
      selectedId: es.output.selectedId,
    }
    const micDevices = es.mic.devices.map((d) => ({ id: d.id, label: d.label }))

    // Что показывать вместо движка: итог без движка, ожидание принятого, вызов.
    let phase: CallPhase
    let endReason: CallEndReason | null = null
    let fromEngine = true
    if (this.localEnd) {
      phase = 'ended'
      endReason = this.localEnd.reason
      fromEngine = false
    } else if (this.accepting && es.callId !== this.accepting.callId) {
      phase = 'joining'
      fromEngine = false
    } else if (this.outgoing) {
      phase = 'ringing'
      // Звонящий уже в комнате (call.state ringing): микрофон и устройства — от движка.
      fromEngine = es.callId !== null && es.callId === this.outgoing.callId
    } else if (this.engineStale || (es.callId !== null && this.cancelled.has(es.callId))) {
      phase = 'idle'
      fromEngine = false
    } else {
      phase = es.phase
      endReason = engineEndReason(es)
    }

    const kind = (fromEngine ? es.kind : null) ?? this.kindHint ?? info?.kind ?? null
    const isDirect = kind === 'direct'
    const isGuest = es.isGuest
    return {
      phase,
      endReason,
      kind,
      callId: fromEngine ? es.callId : (this.outgoing?.callId ?? this.accepting?.callId ?? null),
      chatId: this.chatId,
      title,
      startedAt: fromEngine && phase !== 'ringing' ? es.startedAt : null,
      capacity: es.capacity,
      participants: fromEngine ? participantViews(es) : [],
      self: {
        peerId: fromEngine ? es.selfPeerId : null,
        isGuest,
        canShareScreen: es.screen.canShareScreen,
      },
      mic: {
        status: fromEngine ? micStatus(es) : 'off',
        devices: micDevices,
        selectedId: es.mic.selectedId,
        stream: fromEngine ? es.mic.stream : null,
      },
      speaker,
      screen: {
        sharerPeerId: fromEngine ? es.screen.sharerPeerId : null,
        stream: fromEngine ? es.screen.stream : null,
      },
      chat: { messages: this.chatViews },
      guestLink: isDirect || isGuest ? null : this.guestLink,
      guestLinkBusy: this.guestLinkBusy,
      audioBlocked: fromEngine ? es.audioBlocked : false,
    }
  }
}
