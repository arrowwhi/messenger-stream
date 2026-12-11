// Оптимистичная отправка сообщений.
//
// `client_id` создаётся один раз при вводе — до первой попытки — и не меняется ни в
// withRetry, ни при ручном «Повторить», ни после восстановления связи: сервер на повтор
// вернёт уже созданное сообщение, дублей нет. Ответ REST и `message.new` по WS
// сопоставляются с неотправленным по `client_id` (useConversationStore.receive).
//
// Сообщения одного чата уходят строго по очереди: так id на сервере идут в порядке ввода.
// Пока нет связи (realtime не online или запрос упал с `network`), сообщение ждёт в
// очереди со статусом «отправляется» и уходит после восстановления. Ошибки 4xx
// (422 — текст не прошёл проверку, 409 — конфликт client_id) не повторяются сами:
// пузырь получает «Не отправлено. Повторить».

import { api, createClientId, isApiError, withRetry } from '@/api'
import { applyMessage } from '@/entities/chat'
import { getConversation, type PendingMessage } from '@/entities/message'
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
/** Последняя попытка упала с `network`: очередь стоит до пробы, `ready` или «Повторить». */
let waitingForNetwork = false

function online(): boolean {
  return realtime.status() === 'online' && !waitingForNetwork
}

function scheduleProbe(meId: number): void {
  if (probeTimer !== undefined) return
  probeDelay = probeDelay ? Math.min(probeDelay * 2, PROBE_MAX_MS) : PROBE_MIN_MS
  probeTimer = setTimeout(() => {
    probeTimer = undefined
    // Пробный запрос — первое сообщение из очереди: удача снимет флаг «нет связи».
    waitingForNetwork = false
    resumeAll(meId)
  }, probeDelay)
}

/** Ошибка, которую бессмысленно повторять без изменений: показать и ждать решения. */
function permanentError(e: unknown): string | null {
  if (!isApiError(e)) return null
  if (e.code === 'network' || e.status >= 500 || e.status === 429) return null
  return e.message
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
    store.setNetworkDown(false)
    store.receive(message, meId)
    applyMessage(message, meId)
  } catch (e) {
    // Пока шёл запрос, сообщение могло прийти по WS — тогда ошибка уже неважна.
    const still = getConversation().pending[p.chatId]?.some((x) => x.clientId === p.clientId)
    if (!still) return
    if (isApiError(e, 'network')) {
      waitingForNetwork = true
      store.setNetworkDown(true)
      store.updatePending(p.chatId, p.clientId, { status: 'queued' })
      scheduleProbe(meId)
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

/** Отправить очередь чата по одному сообщению, пока есть ждущие и есть связь. */
async function pump(chatId: number, meId: number): Promise<void> {
  if (pumping.has(chatId)) return
  pumping.add(chatId)
  try {
    for (;;) {
      if (!online()) return
      const next = getConversation().pending[chatId]?.find((p) => p.status === 'queued')
      if (!next) return
      await attempt(next, meId)
    }
  } finally {
    pumping.delete(chatId)
  }
}

/** Отправить текст: сразу появляется пузырь «отправляется». Текст уже обрезан по краям. */
export function sendMessage(chatId: number, text: string, meId: number): void {
  getConversation().addPending({
    clientId: createClientId(),
    chatId,
    text,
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
 * причине (5xx, 429). Упавшее с ошибкой проверки (422/409) ждёт ручного «Повторить».
 */
export function resumeAll(meId: number): void {
  waitingForNetwork = false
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

/** Сброс при выходе: неотправленные и таймер повтора. */
export function resetSendQueue(): void {
  if (probeTimer !== undefined) clearTimeout(probeTimer)
  probeTimer = undefined
  probeDelay = 0
  waitingForNetwork = false
  const store = getConversation()
  for (const [id, list] of Object.entries(store.pending)) {
    for (const p of list) store.removePending(Number(id), p.clientId)
  }
}
