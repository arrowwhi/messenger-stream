// Модель гостевого входа в звонок по ссылке /g/:token (DESIGN.md F2–F6, api/PROTOCOL.md §8).
//
//   checking ──превью──▶ entry ──POST session──▶ connecting ──ready /ws/guest──▶ call
//      ▲  │                 ▲                        │                          │
//      │  └▶ error          └─ «Назад» (MicGate, ────┤                          ├─▶ ended
//      │                        нет связи)           │                          │
//      └──── 4401 до ready (токен отвергнут) ◀───────┘                          └─▶ error (room_full,
//                                                                                    replaced)
//
// Из connecting без `ready` за CONNECT_TIMEOUT_MS — error `network`; «Повторить» на ошибке
// с сохранённой сессией подключается снова с тем же токеном.
//
// 4401 значит разное до и после `ready`:
// - в connecting (например, перезагрузка вкладки с погасшим токеном) — токен отвергнут:
//   забыть его и проверить ссылку. Так отозванная или неверная ссылка показывает
//   «Ссылка не работает», а живая ведёт к форме входа;
// - в call сервер закрывает соединение сам: после `call.ended`, после своего `call.leave`
//   (`call.peer.left {left}` о себе → `ack` → 4401) и после ответа `unauthorized`/`not_found`
//   на `call.join` в уже закрытую комнату. Это конец звонка, а не сбой: ended с причиной
//   `left`, если выход начат (`actions.leave` из звонка или `call.peer.left {left}` о себе),
//   иначе `ended`. Ссылку не перепроверяем — после конца звонка превью всё равно 404.
// Токен из вкладки удаляется сразу, как только выход начат, не дожидаясь 4401.
//
// После 429 повтор (вход или «Повторить») всегда заблокирован до `retryAt`: не меньше
// `retry_after`, а без него или при нуле — DEFAULT_RETRY_AFTER_S.
//
// Модель владеет жизнью гостевой сессии: хранит токен во вкладке (storage.ts), подключает
// и отключает `/ws/guest`, создаёт и освобождает контроллер звонка. Сам звонок (микрофон,
// фазы, чат) — дело контроллера (`CallController`), экраны читают его через CallProvider.
//
// Зависимости передаются снаружи (`defaultGuestFlowDeps` в model/useGuestFlow.ts) — в тестах
// подставляются свои.

import { isApiError } from '@/api'
import type { CallActions, CallEndReason, CallPhase } from '@/features/call/model'
import type { WsStatus } from '@/ws'
import type { GuestSessionStorage } from './storage'
import type {
  GuestCallController,
  GuestErrorKind,
  GuestFlowState,
  GuestLinkPreview,
  GuestSession,
  StoredGuestSession,
} from './types'
import { normalizeGuestName, validateGuestName, type GuestNameError } from './validation'

/** Пауза после 429 без `retry_after` (или с нулём), с: окно лимита входа гостя — минута. */
export const DEFAULT_RETRY_AFTER_S = 60

/** Самая короткая пауза после 429, с: дробный `retry_after` не даёт повторить сразу. */
export const MIN_RETRY_AFTER_S = 1

/**
 * Сколько ждать `ready` на `/ws/guest`, мс. У клиента WebSocket своего таймаута нет: при
 * обрывах (1006, 4408, 403 до апгрейда) он переподключается бесконечно, а гость без срока
 * видел бы спиннер. После срока — ошибка «нет соединения» с «Повторить».
 */
export const CONNECT_TIMEOUT_MS = 20_000

/** Что модели нужно от клиента WebSocket (`@/ws`). */
export interface GuestWs {
  connectGuest(token: string): void
  disconnect(): void
  status(): WsStatus
  subscribeStatus(handler: (status: WsStatus) => void): () => void
  /** Кадр `call.ended` (звонок закрылся — токен гостя гаснет). */
  onCallEnded(handler: (payload: { call_id: string }) => void): () => void
  /** Кадр `call.peer.left`: о себе с `left` — сервер принял свой `call.leave`, дальше 4401. */
  onPeerLeft(
    handler: (payload: { call_id: string; peer_id: string; reason: string }) => void,
  ): () => void
}

export interface GuestCallInput {
  linkToken: string
  session: StoredGuestSession
}

export interface GuestFlowDeps {
  preview(linkToken: string, signal: AbortSignal): Promise<GuestLinkPreview>
  createSession(linkToken: string, name: string, signal: AbortSignal): Promise<GuestSession>
  ws: GuestWs
  storage: GuestSessionStorage
  /** Контроллер звонка гостя — точка подстановки адаптера Ф11 (см. controller.ts). */
  createController(input: GuestCallInput): Promise<GuestCallController>
  now?: () => number
}

/** Ошибка, которой нет смысла показывать «Повторить» как сбой: запрос отменён. */
function isAbort(e: unknown): boolean {
  return isApiError(e, 'aborted') || (e instanceof DOMException && e.name === 'AbortError')
}

export class GuestFlow {
  private state: GuestFlowState = { kind: 'checking' }
  private readonly listeners = new Set<() => void>()
  private readonly now: () => number

  /** Номер «эпохи»: каждый переход, отменяющий начатое, его увеличивает. */
  private epoch = 0
  private abort: AbortController | null = null
  private lastName = ''

  // Текущий заход в звонок (connecting/call)
  private controller: GuestCallController | null = null
  private offCall: (() => void)[] = []
  private wsConnected = false
  /** Гость начал выход из звонка: следующий 4401 — «вы вышли», токен уже удалён. */
  private leaving = false

  constructor(
    readonly linkToken: string,
    private readonly deps: GuestFlowDeps,
  ) {
    this.now = deps.now ?? Date.now
  }

  getState = (): GuestFlowState => this.state

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  /**
   * Начать: сохранённая во вкладке сессия — сразу в звонок (перезагрузка вкладки), иначе
   * проверка ссылки. Повторный вызов начинает с чистого листа.
   */
  start(): void {
    this.stop()
    const stored = this.deps.storage.load(this.linkToken)
    if (stored) this.connect(stored)
    else this.check()
  }

  /** Остановить всё (размонтирование страницы). Токен во вкладке остаётся. */
  stop(): void {
    this.epoch++
    this.abort?.abort()
    this.abort = null
    this.closeCall()
  }

  // ——— Действия экрана ———

  /** Проверить ссылку (заново): «Повторить», «Попробовать снова», «Проверить ссылку ещё раз». */
  check(): void {
    this.closeCall()
    const epoch = ++this.epoch
    this.abort?.abort()
    const abort = new AbortController()
    this.abort = abort
    this.set({ kind: 'checking' })
    this.deps.preview(this.linkToken, abort.signal).then(
      (preview) => {
        if (epoch !== this.epoch) return
        if (preview.count >= preview.capacity) {
          this.fail('room_full')
          return
        }
        this.set({
          kind: 'entry',
          preview,
          name: this.lastName,
          submitting: false,
          nameError: null,
          alert: null,
          retryAt: null,
        })
      },
      (e: unknown) => {
        if (epoch !== this.epoch || isAbort(e)) return
        this.failFrom(e)
      },
    )
  }

  /** «Войти в звонок»: имя → гостевая сессия → `/ws/guest`. */
  submit(rawName: string): void {
    const s = this.state
    if (s.kind !== 'entry' || s.submitting) return
    if (s.retryAt !== null && s.retryAt > this.now()) return
    const name = normalizeGuestName(rawName)
    this.lastName = name
    const invalid = validateGuestName(name)
    if (invalid) {
      this.set({ ...s, name, nameError: invalid, alert: null })
      return
    }
    const epoch = ++this.epoch
    this.abort?.abort()
    const abort = new AbortController()
    this.abort = abort
    this.set({ ...s, name, submitting: true, nameError: null, alert: null, retryAt: null })
    this.deps.createSession(this.linkToken, name, abort.signal).then(
      (created) => {
        if (epoch !== this.epoch) return
        const session: StoredGuestSession = {
          guestToken: created.guest_token,
          callId: created.call_id,
          peer: created.peer,
          chatTitle: s.preview.chat_title,
          participants: s.preview.participants,
        }
        this.deps.storage.save(this.linkToken, session)
        this.connect(session)
      },
      (e: unknown) => {
        if (epoch !== this.epoch || isAbort(e)) return
        this.onSubmitError(e, name)
      },
    )
  }

  /**
   * Повтор из состояния ошибки. Сессия во вкладке есть (4409, нет `ready` за срок, сбой
   * контроллера) — снова подключиться с тем же токеном, как при перезагрузке; иначе проверить
   * ссылку. Токен, который больше не годится, сервер отвергнет кодом 4401 — тогда к ссылке.
   */
  retry(): void {
    const s = this.state
    if (s.kind !== 'error') return
    if (s.retryAt !== null && s.retryAt > this.now()) return
    const stored = this.deps.storage.load(this.linkToken)
    if (stored) this.connect(stored)
    else this.check()
  }

  /** Есть ли во вкладке сессия гостя: тогда «Повторить» вернёт в неё, а не к форме. */
  hasSession(): boolean {
    return this.deps.storage.load(this.linkToken) !== null
  }

  /**
   * «Назад» с проверки микрофона или с ожидания без связи, «Войти заново» с ошибки: закрыть
   * соединение, забыть сессию и вернуться к проверке ссылки (форма с тем же именем).
   */
  back(): void {
    this.deps.storage.clear(this.linkToken)
    this.check()
  }

  // ——— Звонок ———

  /** Подключиться к `/ws/guest` с сессией и, когда придёт `ready`, войти в звонок. */
  private connect(session: StoredGuestSession): void {
    this.closeCall()
    const epoch = ++this.epoch
    this.leaving = false
    this.set({ kind: 'connecting', lost: false })

    let controller: GuestCallController | null = null
    let wsOpen = false
    const enterIfReady = () => {
      if (epoch !== this.epoch || !controller || !wsOpen || this.state.kind !== 'connecting') return
      this.enter(controller, session)
    }

    const { ws } = this.deps
    this.offCall.push(
      ws.subscribeStatus((status) => {
        if (epoch !== this.epoch) return
        this.onWsStatus(status)
        if (status.kind === 'open' && !wsOpen) {
          wsOpen = true
          enterIfReady()
        }
      }),
      ws.onCallEnded((payload) => {
        if (epoch !== this.epoch || payload.call_id !== session.callId) return
        this.finish({ kind: 'ended', reason: this.leaving ? 'left' : 'ended' })
      }),
      ws.onPeerLeft((payload) => {
        if (epoch !== this.epoch || payload.call_id !== session.callId) return
        if (payload.reason !== 'left' || !this.isSelf(payload.peer_id, session)) return
        this.startLeaving()
      }),
    )
    const timer = setTimeout(() => {
      if (epoch !== this.epoch || this.state.kind !== 'connecting') return
      this.closeCall()
      // Поздний ответ createController этого захода больше ничего не меняет.
      this.epoch++
      this.fail('network')
    }, CONNECT_TIMEOUT_MS)
    this.offCall.push(() => clearTimeout(timer))
    ws.connectGuest(session.guestToken)
    this.wsConnected = true
    // Соединение с тем же токеном уже открыто (повтор без перезагрузки) — статус не сменится.
    const current = ws.status()
    if (current.kind === 'open') wsOpen = true
    else this.onWsStatus(current)

    this.deps.createController({ linkToken: this.linkToken, session }).then(
      (created) => {
        if (epoch !== this.epoch) {
          created.dispose?.()
          return
        }
        controller = created
        this.controller = created
        enterIfReady()
      },
      (e: unknown) => {
        if (epoch !== this.epoch) return
        console.error('guest: cannot create call controller', e)
        this.closeCall()
        this.fail('failed')
      },
    )
  }

  /** `ready` пришёл и контроллер готов: экраны звонка, вход (MicGate — фаза preparing). */
  private enter(controller: GuestCallController, session: StoredGuestSession): void {
    const epoch = this.epoch
    let prev: CallPhase = controller.getSnapshot().phase
    this.offCall.push(
      controller.subscribe(() => {
        if (epoch !== this.epoch) return
        const snapshot = controller.getSnapshot()
        const phase = snapshot.phase
        if (phase === prev) return
        const was = prev
        prev = phase
        if (phase === 'ended') this.onCallEnded(snapshot.endReason)
        // «Назад» на проверке микрофона: звонка ещё не было — обратно к форме входа.
        else if (phase === 'idle' && was === 'preparing') this.back()
      }),
    )
    this.set({ kind: 'call', controller: this.watchLeave(controller), session })
    controller.actions.join({ guest: true })
  }

  /**
   * Тот же контроллер для экранов, но `actions.leave` сначала отмечает начатый выход: сервер
   * после `call.leave` закроет соединение кодом 4401, и это может случиться раньше, чем
   * контроллер сменит фазу на ended. «Отмена» на проверке микрофона (звонка ещё не было) —
   * не выход, её разбирает подписка в `enter` (idle после preparing → «Назад»).
   *
   * Решение: `leave` из любой другой фазы (joining, active, reconnecting, failed…) — выход.
   * Из `failed` тоже: гость сам отказался от звонка, и токен ему больше не нужен. Токен
   * удаляется сразу, итог — «Вы вышли», что бы потом ни сказали контроллер или сервер.
   */
  private watchLeave(controller: GuestCallController): GuestCallController {
    const actions: CallActions = {
      ...controller.actions,
      leave: () => {
        const { phase } = controller.getSnapshot()
        if (phase !== 'idle' && phase !== 'preparing') this.startLeaving()
        controller.actions.leave()
      },
    }
    return {
      getSnapshot: () => controller.getSnapshot(),
      subscribe: (listener) => controller.subscribe(listener),
      onEvent: (listener) => controller.onEvent(listener),
      actions,
    }
  }

  /** Выход начат: токен больше не понадобится — удалить его, не дожидаясь 4401. */
  private startLeaving(): void {
    this.leaving = true
    this.deps.storage.clear(this.linkToken)
  }

  private isSelf(peerId: string, session: StoredGuestSession): boolean {
    if (peerId === session.peer.peer_id) return true
    return this.state.kind === 'call' && this.state.controller.getSnapshot().self.peerId === peerId
  }

  private onCallEnded(reason: CallEndReason | null): void {
    // Выход начат: что бы ни сказал контроллер, для гостя это «вы вышли».
    if (this.leaving) this.finish({ kind: 'ended', reason: 'left' })
    else if (reason === 'room_full')
      this.finish({ kind: 'error', error: 'room_full', retryAt: null })
    else if (reason === 'replaced') {
      // Место заняла другая вкладка с тем же токеном: токен ещё действует, не удаляем.
      this.closeCall()
      this.fail('replaced')
    } else this.finish({ kind: 'ended', reason })
  }

  private onWsStatus(status: WsStatus): void {
    if (this.state.kind === 'connecting') {
      // До `ready`: показать «нет связи» с «Назад», пока клиент переподключается.
      const lost = status.kind === 'reconnecting' || status.kind === 'offline'
      if (lost !== this.state.lost) this.set({ kind: 'connecting', lost })
    }
    if (status.kind !== 'closed') return
    if (status.reason === 'auth') {
      if (this.state.kind === 'call') {
        // 4401 после `ready`: сервер закрыл соединение после своего выхода, `call.ended` или
        // ответа unauthorized/not_found на вход — звонок для гостя закончился. Обрыв (`lost`)
        // токен на сервере не гасит (место держится 30 с, токен жив до конца звонка), поэтому
        // 4401 на переподключении значит, что звонок кончился, пока гостя не было.
        this.finish({ kind: 'ended', reason: this.leaving ? 'left' : 'ended' })
        return
      }
      // 4401 до `ready`: токен отвергнут (погас вместе с комнатой) — забыть его и проверить
      // ссылку: отозванная — «Ссылка не работает», живая — форма входа.
      this.deps.storage.clear(this.linkToken)
      this.check()
    } else {
      // 4409: тот же гость открыл звонок в другой вкладке.
      this.closeCall()
      this.fail('replaced')
    }
  }

  /** Звонок для гостя закончился: токен больше не нужен. */
  private finish(next: GuestFlowState): void {
    this.deps.storage.clear(this.linkToken)
    this.closeCall()
    this.epoch++
    this.set(next)
  }

  /** Отписки, контроллер, соединение текущего захода. */
  private closeCall(): void {
    const offs = this.offCall
    this.offCall = []
    for (const off of offs) off()
    this.controller?.dispose?.()
    this.controller = null
    if (this.wsConnected) {
      this.wsConnected = false
      this.deps.ws.disconnect()
    }
  }

  // ——— Ошибки ———

  private onSubmitError(e: unknown, name: string): void {
    const s = this.state
    if (s.kind !== 'entry') return
    const base = { ...s, name, submitting: false }
    if (isApiError(e, 'guest_link_invalid') || isApiError(e, 'not_found')) {
      this.fail('invalid')
    } else if (isApiError(e, 'room_full')) {
      this.fail('room_full')
    } else if (isApiError(e, 'validation_failed')) {
      const code = (e.fields?.name ?? 'invalid') as GuestNameError
      this.set({ ...base, nameError: code })
    } else if (isApiError(e, 'rate_limited')) {
      this.set({ ...base, alert: 'rate_limited', retryAt: this.retryAt(e.retryAfter) })
    } else if (isApiError(e, 'network')) {
      this.set({ ...base, alert: 'network' })
    } else {
      this.set({ ...base, alert: 'failed' })
    }
  }

  private failFrom(e: unknown): void {
    if (isApiError(e, 'guest_link_invalid') || isApiError(e, 'not_found')) this.fail('invalid')
    else if (isApiError(e, 'room_full')) this.fail('room_full')
    else if (isApiError(e, 'rate_limited')) this.fail('rate_limited', this.retryAt(e.retryAfter))
    else if (isApiError(e, 'network')) this.fail('network')
    else this.fail('failed')
  }

  /**
   * До какого момента повтор после 429 заблокирован. Пауза есть всегда: `retry_after: 0`
   * (или `Retry-After` с прошедшей датой) раньше давал `retryAt: null`, и «Повторить»
   * сразу снова упиралась в лимит.
   */
  private retryAt(retryAfter: number | undefined): number {
    const seconds =
      retryAfter !== undefined && Number.isFinite(retryAfter) && retryAfter > 0
        ? Math.max(retryAfter, MIN_RETRY_AFTER_S)
        : DEFAULT_RETRY_AFTER_S
    return this.now() + seconds * 1000
  }

  private fail(error: GuestErrorKind, retryAt: number | null = null): void {
    this.set({ kind: 'error', error, retryAt })
  }

  private set(next: GuestFlowState): void {
    this.state = next
    this.listeners.forEach((listener) => listener())
  }
}
