import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, type S } from '@/api'
import { getConversation, useConversationStore } from '@/entities/message'
import { useSessionStore } from '@/entities/session'
import { reactToMessage, receiveReactions, resetReactions } from './reactToMessage'

const set = vi.hoisted(() => vi.fn())
const remove = vi.hoisted(() => vi.fn())

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: { ...actual.api, reactions: { set, remove } },
    // Повторы — сразу, без пауз: до 4 попыток, пока ошибка временная.
    withRetry: async <T>(fn: (attempt: number) => Promise<T>) => {
      for (let attempt = 0; ; attempt++) {
        try {
          return await fn(attempt)
        } catch (e) {
          if (attempt >= 3 || !(e instanceof actual.ApiError) || e.status < 500) throw e
        }
      }
    },
  }
})

const toastShow = vi.hoisted(() => vi.fn())
vi.mock('@/shared/ui', () => ({ toast: { show: toastShow } }))

const ME = 1
const CHAT = 10
const MSG = 500

/** Ответ сервера, который тест отпускает вручную. */
interface Deferred {
  resolve: () => void
  reject: (e: unknown) => void
}
let calls: { op: 'set' | 'remove'; emoji?: string; d: Deferred }[] = []
/** Серверное состояние: моя реакция. */
let server: string | null = null

function reactionsOf(emoji: string | null): S['Reaction'][] {
  return emoji ? [{ emoji: emoji as S['Emoji'], count: 1, mine: true, user_ids: [ME] }] : []
}

function respond(): S['MessageReactions'] {
  return { chat_id: CHAT, message_id: MSG, reactions: reactionsOf(server) }
}

function enqueue(op: 'set' | 'remove', emoji?: string) {
  return new Promise<S['MessageReactions']>((resolve, reject) => {
    calls.push({
      op,
      emoji,
      d: {
        resolve: () => {
          server = op === 'set' ? emoji! : null
          resolve(respond())
        },
        reject,
      },
    })
  })
}

async function flush() {
  for (let i = 0; i < 10; i++) await new Promise((r) => setTimeout(r, 0))
}

const shown = () => getConversation().items[0]!.reactions

const unavailable = () => new ApiError(503, 'internal', 'x')

beforeEach(() => {
  calls = []
  server = null
  resetReactions()
  useSessionStore.setState({ user: { id: ME } as unknown as S['Me'] })
  toastShow.mockReset()
  set
    .mockReset()
    .mockImplementation((_id: number, body: { emoji: string }) => enqueue('set', body.emoji))
  remove.mockReset().mockImplementation(() => enqueue('remove'))
  useConversationStore.setState({
    chatId: CHAT,
    status: 'ready',
    items: [
      {
        id: MSG,
        chat_id: CHAT,
        author_id: 2,
        kind: 'text',
        text: 'привет',
        reply_to: null,
        system: null,
        reactions: [],
        client_id: null,
        created_at: new Date().toISOString(),
      } as S['Message'],
    ],
  })
})

describe('reactToMessage', () => {
  it('👍 (503, повтор) → снять → поздний ответ PUT не перебивает снятие', async () => {
    reactToMessage(CHAT, MSG, '👍', ME)
    expect(shown()).toEqual(reactionsOf('👍'))
    await flush()
    calls[0]!.d.reject(unavailable())
    await flush()
    expect(calls).toHaveLength(2) // повтор PUT

    // Пока повтор идёт — сняли. Второй запрос не уходит, показ — снято.
    reactToMessage(CHAT, MSG, '👍', ME)
    expect(shown()).toEqual([])
    await flush()
    expect(calls).toHaveLength(2)

    // Поздний ответ на PUT: в стор не попадает, следом уходит DELETE.
    calls[1]!.d.resolve()
    await flush()
    expect(shown()).toEqual([])
    expect(calls.map((c) => c.op)).toEqual(['set', 'set', 'remove'])

    calls[2]!.d.resolve()
    await flush()
    expect(server).toBeNull()
    expect(shown()).toEqual([])
    expect(toastShow).not.toHaveBeenCalled()
  })

  it('нажатия туда и обратно, пока запрос идёт, — второй запрос не нужен', async () => {
    reactToMessage(CHAT, MSG, '👍', ME)
    reactToMessage(CHAT, MSG, '👍', ME) // снять
    reactToMessage(CHAT, MSG, '👍', ME) // снова поставить
    await flush()
    calls[0]!.d.resolve()
    await flush()
    expect(calls).toHaveLength(1)
    expect(shown()).toEqual(reactionsOf('👍'))
  })

  it('ошибка за последнее желаемое — откат к серверному и тост', async () => {
    reactToMessage(CHAT, MSG, '🔥', ME)
    await flush()
    calls[0]!.d.reject(new ApiError(422, 'validation_failed', 'x'))
    await flush()
    expect(shown()).toEqual([])
    expect(toastShow).toHaveBeenCalledTimes(1)
  })

  it('событие во время запроса становится подтверждённым, показ — желаемое', async () => {
    reactToMessage(CHAT, MSG, '😂', ME)
    await flush()
    const other = { emoji: '👍' as const, count: 1, mine: false, user_ids: [2] }
    receiveReactions(CHAT, MSG, [other])
    expect(shown().map((r) => r.emoji)).toEqual(['👍', '😂'])
    calls[0]!.d.resolve()
    await flush()
    expect(shown()).toEqual(reactionsOf('😂'))
  })

  it('сессия сменилась во время повтора — следующий запрос не уходит', async () => {
    reactToMessage(CHAT, MSG, '👍', ME)
    await flush()
    useSessionStore.setState({ user: { id: 99 } as unknown as S['Me'] })
    calls[0]!.d.reject(unavailable())
    await flush()
    expect(calls).toHaveLength(1)
    expect(toastShow).not.toHaveBeenCalled()
  })
})
