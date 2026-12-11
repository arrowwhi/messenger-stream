import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { S } from '@/api'
import { useConversationStore } from './conversationStore'

const list = vi.hoisted(() => vi.fn())

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return { ...actual, api: { ...actual.api, messages: { ...actual.api.messages, list } } }
})

const CHAT = 10
const ME = 1

function msg(id: number): S['Message'] {
  return {
    id,
    chat_id: CHAT,
    author_id: 2,
    kind: 'text',
    text: `сообщение ${id}`,
    reply_to: null,
    system: null,
    reactions: [],
    client_id: null,
    created_at: new Date().toISOString(),
  }
}

function page(ids: number[], before: boolean, after: boolean): S['MessagePage'] {
  return {
    items: ids.map(msg),
    has_more_before: before,
    has_more_after: after,
  } as S['MessagePage']
}

type Params = { before?: number; after?: number; around?: number }
let replies: { params: Params; resolve: (p: S['MessagePage']) => void }[] = []

async function flush() {
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 0))
}

const ids = () => useConversationStore.getState().items.map((m) => m.id)

beforeEach(() => {
  replies = []
  list
    .mockReset()
    .mockImplementation(
      (_chat: number, params: Params) =>
        new Promise((resolve) => replies.push({ params, resolve })),
    )
  useConversationStore.setState({
    chatId: CHAT,
    status: 'ready',
    items: [100, 101, 102].map(msg),
    hasMoreBefore: true,
    hasMoreAfter: false,
    olderStatus: 'idle',
    newerStatus: 'idle',
  })
})

describe('jumpTo', () => {
  it('оригинала нет — окно и подгрузка старых не отменяются', async () => {
    void useConversationStore.getState().loadOlder()
    const jump = useConversationStore.getState().jumpTo(5)
    expect(useConversationStore.getState().jumping).toBe(true)
    expect(replies.map((r) => r.params.around ?? r.params.before)).toEqual([100, 5])
    replies[1]!.resolve(page([7, 8], true, true))
    expect(await jump).toBe('missing')
    expect(useConversationStore.getState().jumping).toBe(false)
    expect(ids()).toEqual([100, 101, 102])

    replies[0]!.resolve(page([98, 99], false, true))
    await flush()
    expect(ids()).toEqual([98, 99, 100, 101, 102])
  })

  it('оригинал найден — окно заменено, пришедшее во время загрузки не потеряно', async () => {
    const seq = useConversationStore.getState().windowSeq
    const jump = useConversationStore.getState().jumpTo(101)
    expect(await jump).toBe('ok') // уже в окне — без запроса
    expect(list).not.toHaveBeenCalled()

    const far = useConversationStore.getState().jumpTo(50)
    useConversationStore.getState().receive(msg(103), ME)
    replies[0]!.resolve(page([49, 50, 51, 102], true, false))
    expect(await far).toBe('ok')
    expect(useConversationStore.getState().jumping).toBe(false)
    expect(ids()).toEqual([49, 50, 51, 102, 103])
    expect(useConversationStore.getState().windowSeq).toBe(seq + 1)
  })
})
