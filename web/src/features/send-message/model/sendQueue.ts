// Оптимистичная отправка сообщений.
//
// `client_id` создаётся один раз при вводе — до первой попытки — и не меняется ни в
// withRetry, ни при ручном «Повторить», ни после восстановления связи: сервер на повтор
// вернёт уже созданное сообщение, дублей нет. Ответ REST и `message.new` по WS
// сопоставляются с неотправленным по `client_id` (useConversationStore.receive).
//
// Отправка от WebSocket не зависит: POST уходит сразу. Очередь встаёт на ожидание, только
// если запрос не дошёл до сервера или тот не ответил за таймаут клиента (`network`), или
// браузер сообщает, что сети нет (`navigator.onLine === false`). Досылка — по событию окна `online`, по `ready` и переходу
// статуса realtime в `online`, по пробе с нарастающей паузой и по «Повторить». Подписки
// заведены на уровне модуля, поэтому очередь уходит и когда открыт список чатов.
//
// Сообщения одного чата уходят строго по очереди: так id на сервере идут в порядке ввода.
// - Временная ошибка (5xx, 429 после повторов withRetry) останавливает очередь чата:
//   упавшее получает «Не отправлено. Повторить», следующие ждут за ним со статусом
//   «отправляется». «Повторить» или досылка после восстановления связи продолжают очередь
//   с упавшего.
// - Постоянная ошибка (422 — текст не прошёл проверку или исходного сообщения ответа нет,
//   409 — конфликт client_id) очередь не держит: упавшее помечается ошибкой и
//   пропускается, следующие уходят.

import { api, createClientId, fieldErrors, isApiError, withRetry, type S } from '@/api'
import { applyMessage } from '@/entities/chat'
import { getConversation, type PendingMessage } from '@/entities/message'
import { useSessionStore } from '@/entities/session'
import { realtime } from '@/shared/realtime'
import { toast } from '@/shared/ui'

/** Лимит длины текста по контракту (`SendMessageRequest.text`). */
export const MESSAGE_MAX_LENGTH = 4000

/** Чаты, очередь которых сейчас отправляется. */
const pumping = new Set<number>()

/** Повтор очереди после сетевой ошибки, если связь не сообщила о себе раньше. */
let probeTimer: ReturnType<typeof setTimeout> | undefined
let probeDelay = 0
const PROBE_MIN_MS = 3000
const PROBE_MAX_MS = 30000
/** Последняя попытка упала с `network`: очередь стоит до пробы, события связи или «Повторить». */
let waitingForNetwork = false
/**
 * Связь сообщила о себе, пока запрос был в пути: если он всё же упадёт с `network`,
 * повторить сразу, а не ждать пробы.
 */
let resumeRequested = false

function browserOffline(): boolean {
  return typeof navigator !== 'undefined' && navigator.onLine === false
}

function canSend(): boolean {
  return !waitingForNetwork && !browserOffline()
}

function currentUserId(): number | null {
  return useSessionStore.getState().user?.id ?? null
}

function scheduleProbe(): void {
  if (probeTimer !== undefined) return
  probeDelay = probeDelay ? Math.min(probeDelay * 2, PROBE_MAX_MS) : PROBE_MIN_MS
  probeTimer = setTimeout(() => {
    probeTimer = undefined
    // Пробный запрос — первое сообщение из очереди: удача снимет флаг «нет связи».
    resumeAll()
  }, probeDelay)
}

/** Ошибка, которую бессмысленно повторять без изменений: показать и ждать решения. */
function permanentError(e: unknown): string | null {
  if (!isApiError(e)) return null
  if (e.code === 'network' || e.status >= 500 || e.status === 429) return null
  if (fieldErrors(e).reply_to_id) return 'Исходное сообщение недоступно'
  return e.message
}

/** Неотправленное ещё ждёт ответа сервера (не снято и не подтверждено по WS). */
function stillPending(p: PendingMessage): boolean {
  const current = getConversation().pending[p.chatId]?.find((x) => x.clientId === p.clientId)
  return current !== undefined && current.status !== 'sent'
}

async function attempt(p: PendingMessage, meId: number): Promise<void> {
  const store = getConversation()
  store.updatePending(p.chatId, p.clientId, { status: 'sending', error: undefined })
  try {
    const message = await withRetry(() =>
      api.messages.send(p.chatId, {
        text: p.text,
        client_id: p.clientId,
        ...(p.replyToId !== undefined ? { reply_to_id: p.replyToId } : {}),
      }),
    )
    probeDelay = 0
    waitingForNetwork = false
    resumeRequested = false
    store.setNetworkDown(false)
    store.receive(message, meId)
    applyMessage(message, meId)
  } catch (e) {
    // Пока шёл запрос, сообщение могло прийти по WS — тогда ошибка уже неважна.
    if (!stillPending(p)) return
    if (isApiError(e, 'network')) {
      store.updatePending(p.chatId, p.clientId, { status: 'queued' })
      if (resumeRequested && !browserOffline()) {
        resumeRequested = false
        return
      }
      waitingForNetwork = true
      store.setNetworkDown(true)
      scheduleProbe()
      return
    }
    const error = permanentError(e)
    store.updatePending(p.chatId, p.clientId, {
      status: 'failed',
      ...(error !== null ? { error } : {}),
    })
    toast.show({ tone: 'error', text: 'Не удалось отправить' })
  }
}

/**
 * Следующее к отправке в очереди чата: первое неотправленное, не считая подтверждённых
 * (`sent`) и упавших с постоянной ошибкой. Если это упавшее с временной ошибкой —
 * очередь стоит (null).
 */
function nextInQueue(chatId: number): PendingMessage | null {
  const list = getConversation().pending[chatId] ?? []
  for (const p of list) {
    if (p.status === 'sent') continue
    if (p.status === 'failed' && p.error !== undefined) continue
    return p.status === 'queued' ? p : null
  }
  return null
}

/** Отправить очередь чата по одному сообщению, пока есть ждущие и можно отправлять. */
async function pump(chatId: number, meId: number): Promise<void> {
  if (pumping.has(chatId)) return
  pumping.add(chatId)
  try {
    for (;;) {
      const next = nextInQueue(chatId)
      if (!next) return
      if (!canSend()) {
        // Браузер без сети: запрос заведомо не дойдёт — ждём события `online`.
        if (browserOffline()) getConversation().setNetworkDown(true)
        return
      }
      await attempt(next, meId)
    }
  } finally {
    pumping.delete(chatId)
  }
}

/**
 * Отправить текст: сразу появляется пузырь «отправляется» (с цитатой, если это ответ).
 * Текст уже обрезан по краям.
 */
export function sendMessage(
  chatId: number,
  text: string,
  meId: number,
  replyTo?: S['ReplyPreview'],
): void {
  ensureSubscribed()
  getConversation().addPending({
    clientId: createClientId(),
    chatId,
    text,
    ...(replyTo ? { replyToId: replyTo.id, replyTo } : {}),
    status: 'queued',
    createdAt: new Date().toISOString(),
  })
  void pump(chatId, meId)
}

/** «Повторить» у неотправленного: тот же `client_id`, место в ленте не меняется. */
export function retryMessage(chatId: number, clientId: string, meId: number): void {
  waitingForNetwork = false
  getConversation().updatePending(chatId, clientId, { status: 'queued', error: undefined })
  void pump(chatId, meId)
}

/**
 * Связь восстановлена: отправить всё, что ждёт, и повторить упавшее по временной
 * причине (5xx, 429) — с него очередь чата и продолжится. Упавшее с ошибкой проверки
 * (422/409) ждёт ручного «Повторить».
 */
export function resumeAll(): void {
  const meId = currentUserId()
  if (meId === null) return
  waitingForNetwork = false
  if (pumping.size > 0) resumeRequested = true
  const store = getConversation()
  for (const [id, list] of Object.entries(store.pending)) {
    const chatId = Number(id)
    for (const p of list) {
      if (p.status === 'failed' && p.error === undefined) {
        store.updatePending(chatId, p.clientId, { status: 'queued' })
      }
    }
    void pump(chatId, meId)
  }
}

let unsubscribe: (() => void) | null = null

/** Подписки досылки: окно `online`, `ready` и переход статуса realtime в `online`. */
function ensureSubscribed(): void {
  if (unsubscribe || typeof window === 'undefined') return
  const onWindowOnline = () => resumeAll()
  window.addEventListener('online', onWindowOnline)
  const offReady = realtime.onReady(() => resumeAll())
  const offStatus = realtime.onStatus((status) => {
    if (status === 'online') resumeAll()
  })
  unsubscribe = () => {
    window.removeEventListener('online', onWindowOnline)
    offReady()
    offStatus()
  }
}

ensureSubscribed()

if (import.meta.hot) {
  import.meta.hot.dispose(() => {
    unsubscribe?.()
    unsubscribe = null
  })
}

/** Сброс при выходе: неотправленные и таймер повтора. */
export function resetSendQueue(): void {
  if (probeTimer !== undefined) clearTimeout(probeTimer)
  probeTimer = undefined
  probeDelay = 0
  waitingForNetwork = false
  resumeRequested = false
  const store = getConversation()
  for (const [id, list] of Object.entries(store.pending)) {
    for (const p of list) store.removePending(Number(id), p.clientId)
  }
}
