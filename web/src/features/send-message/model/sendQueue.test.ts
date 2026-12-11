import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, type S } from '@/api'
import { getConversation, useConversationStore } from '@/entities/message'
import { useSessionStore } from '@/entities/session'
import { resetSendQueue, resumeAll, retryMessage, sendMessage } from './sendQueue'

const send = vi.hoisted(() => vi.fn())

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: { ...actual.api, messages: { ...actual.api.messages, send } },
    // Без пауз между повторами: одна попытка, ошибка — сразу наружу.
    withRetry: <T>(fn: (attempt: number) => Promise<T>) => fn(0),
  }
})

// Кит интерфейса читает matchMedia при импорте; очереди из него нужен только тост.
vi.mock('@/shared/ui', () => ({ toast: { show: vi.fn() } }))

vi.mock('@/entities/chat', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/entities/chat')>()),
  applyMessage: vi.fn(),
}))

const ME = 1
const CHAT = 10
let nextId = 100
/** Тексты в порядке, в котором их принял «сервер». */
let accepted: string[] = []

type Body = { text: string; client_id: string; reply_to_id?: number }

function serverMessage(body: Body): S['Message'] {
  return {
    id: nextId++,
    chat_id: CHAT,
    author_id: ME,
    kind: 'text',
    text: body.text,
    reply_to: body.reply_to_id ? { id: body.reply_to_id, author_id: 2, text: 'исходное' } : null,
    system: null,
    reactions: [],
    client_id: body.client_id,
    created_at: new Date().toISOString(),
  }
}

/** Ответы сервера по очереди; без заданного — успех. */
let failures: (ApiError | null)[] = []

function settle() {
  return new Promise((resolve) => setTimeout(resolve, 0))
}

async function flush() {
  for (let i = 0; i < 10; i++) await settle()
}

const pendingOf = () => getConversation().pending[CHAT] ?? []

beforeEach(() => {
  nextId = 100
  accepted = []
  failures = []
  send.mockReset()
  send.mockImplementation(async (_chatId: number, body: Body) => {
    await settle()
    const failure = failures.shift()
    if (failure) throw failure
    accepted.push(body.text)
    return serverMessage(body)
  })
  useSessionStore.setState({
    user: { id: ME, login: 'anna', name: 'Анна', email: null } as unknown as S['Me'],
  })
  // Окно открытого чата у конца: принятое сервером встаёт в окно и снимается из очереди.
  useConversationStore.setState({
    chatId: CHAT,
    status: 'ready',
    items: [],
    hasMoreAfter: false,
    pending: {},
    networkDown: false,
  })
})

afterEach(() => {
  resetSendQueue()
})

describe('sendQueue', () => {
  it('сообщения чата уходят строго по очереди и снимаются после ответа', async () => {
    sendMessage(CHAT, 'первое', ME)
    sendMessage(CHAT, 'второе', ME)
    sendMessage(CHAT, 'третье', ME)
    expect(pendingOf().map((p) => p.text)).toEqual(['первое', 'второе', 'третье'])
    await flush()
    expect(accepted).toEqual(['первое', 'второе', 'третье'])
    expect(pendingOf()).toEqual([])
    expect(getConversation().items.map((m) => m.text)).toEqual(['первое', 'второе', 'третье'])
  })

  it('временная ошибка останавливает очередь; «Повторить» продолжает с упавшего тем же client_id', async () => {
    failures = [new ApiError(500, 'internal', 'Ошибка')]
    sendMessage(CHAT, 'первое', ME)
    sendMessage(CHAT, 'второе', ME)
    await flush()
    expect(accepted).toEqual([])
    const [first, second] = pendingOf()
    expect(first?.status).toBe('failed')
    expect(first?.error).toBeUndefined()
    expect(second?.status).toBe('queued')

    const clientId = first!.clientId
    retryMessage(CHAT, clientId, ME)
    await flush()
    expect(accepted).toEqual(['первое', 'второе'])
    expect(
      send.mock.calls.filter(([, body]) => (body as Body).client_id === clientId),
    ).toHaveLength(2)
    expect(pendingOf()).toEqual([])
  })

  it('постоянная ошибка (422) помечает сообщение и очередь не держит', async () => {
    failures = [
      new ApiError(422, 'validation_failed', 'Проверьте данные', { fields: { text: 'too_long' } }),
    ]
    sendMessage(CHAT, 'первое', ME)
    sendMessage(CHAT, 'второе', ME)
    await flush()
    expect(accepted).toEqual(['второе'])
    expect(pendingOf()).toEqual([
      expect.objectContaining({ text: 'первое', status: 'failed', error: 'Проверьте данные' }),
    ])
  })

  it('ответ: reply_to_id уходит на сервер, цитата видна сразу; 422 reply_to_id — постоянная ошибка', async () => {
    const reply = { id: 7, author_id: 2, text: 'исходное' }
    sendMessage(CHAT, 'ответ', ME, reply)
    expect(pendingOf()[0]).toEqual(expect.objectContaining({ replyToId: 7, replyTo: reply }))
    await flush()
    expect((send.mock.calls[0]?.[1] as Body).reply_to_id).toBe(7)

    failures = [
      new ApiError(422, 'validation_failed', 'Проверьте данные', {
        fields: { reply_to_id: 'not_found' },
      }),
    ]
    sendMessage(CHAT, 'на пропавшее', ME, { ...reply, id: 9 })
    sendMessage(CHAT, 'следом', ME)
    await flush()
    expect(pendingOf()).toEqual([
      expect.objectContaining({ status: 'failed', error: 'Исходное сообщение недоступно' }),
    ])
    expect(accepted).toEqual(['ответ', 'следом'])
  })

  it('сеть: сообщение ждёт с флагом «нет связи» и уходит после восстановления', async () => {
    failures = [new ApiError(0, 'network', 'Нет связи')]
    sendMessage(CHAT, 'первое', ME)
    await flush()
    expect(pendingOf()[0]?.status).toBe('queued')
    expect(getConversation().networkDown).toBe(true)

    // Пока очередь ждёт сеть, следующее тоже ждёт — не обгоняет первое.
    sendMessage(CHAT, 'второе', ME)
    await flush()
    expect(accepted).toEqual([])

    resumeAll()
    await flush()
    expect(accepted).toEqual(['первое', 'второе'])
    expect(getConversation().networkDown).toBe(false)
  })
})
