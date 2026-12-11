// Участники групп: загруженные списки по чатам. Экран сведений берёт участников отсюда,
// свои изменения (добавление, удаление, передача) применяет сюда же. Перезагрузка по
// событиям — через chatSync: `chat.updated` группы и восстановление связи перечитывают
// уже загруженные списки.

import { create } from 'zustand'
import { api, isAborted, isApiError, type S } from '@/api'
import { onChatRemoved, onChatUpdated, onRecovered } from './chatSync'

export type MembersStatus = 'idle' | 'loading' | 'ready' | 'error'

interface Entry {
  /** Последний загруженный список (остаётся на время перезагрузки). */
  members?: S['Member'][]
  status: MembersStatus
  error?: unknown
}

interface MembersState {
  byChat: Record<number, Entry>
}

export const useMembersStore = create<MembersState>()(() => ({ byChat: {} }))

// Номер последнего запроса по чату: ответ старого запроса не перетирает новый.
const seqByChat = new Map<number, number>()
let subscribed = false

function patch(chatId: number, next: Partial<Entry>) {
  useMembersStore.setState((s) => {
    const prev = s.byChat[chatId] ?? { status: 'idle' as const }
    return { byChat: { ...s.byChat, [chatId]: { ...prev, ...next } } }
  })
}

function subscribeOnce() {
  if (subscribed) return
  subscribed = true
  const reloadLoaded = (chatId: number) => {
    if (useMembersStore.getState().byChat[chatId]?.members) void loadMembers(chatId)
  }
  onChatUpdated((chat) => {
    if (chat.type === 'group') reloadLoaded(chat.id)
  })
  onChatRemoved((chatId) => forgetMembers(chatId))
  onRecovered(() => {
    for (const id of Object.keys(useMembersStore.getState().byChat)) reloadLoaded(Number(id))
  })
}

/** Участники чата и состояние загрузки. Сам ничего не грузит — см. loadMembers. */
export function useChatMembers(chatId: number): {
  members: S['Member'][] | undefined
  status: MembersStatus
  error: unknown
} {
  const entry = useMembersStore((s) => s.byChat[chatId])
  return {
    members: entry?.members,
    status: entry?.status ?? 'idle',
    error: entry?.error,
  }
}

/**
 * Загрузить (или перечитать) участников группы. Пока идёт перезагрузка, прежний список
 * остаётся на экране. Ошибку возвращает в состоянии, а не исключением.
 */
export async function loadMembers(chatId: number): Promise<void> {
  subscribeOnce()
  const seq = (seqByChat.get(chatId) ?? 0) + 1
  seqByChat.set(chatId, seq)
  const hasList = useMembersStore.getState().byChat[chatId]?.members !== undefined
  patch(chatId, { status: hasList ? 'ready' : 'loading', error: undefined })
  try {
    const page = await api.members.list(chatId)
    if (seqByChat.get(chatId) === seq) patch(chatId, { members: page.items, status: 'ready' })
  } catch (e) {
    if (isAborted(e) || seqByChat.get(chatId) !== seq) return
    // Чат недоступен (удалили, нет прав) — прежний список не показываем
    if (isApiError(e, 'not_found') || isApiError(e, 'forbidden')) {
      forgetMembers(chatId)
      patch(chatId, { status: 'error', error: e })
      return
    }
    // Перезагрузка не удалась по другой причине (сеть) — оставляем прежний список
    if (hasList) return
    patch(chatId, { status: 'error', error: e })
  }
}

/** Заменить список целиком (ответ addMembers — полный список). */
export function setMembers(chatId: number, members: S['Member'][]): void {
  seqByChat.set(chatId, (seqByChat.get(chatId) ?? 0) + 1)
  patch(chatId, { members, status: 'ready', error: undefined })
}

/** Оптимистично убрать участника; возвращает откат. */
export function removeMemberOptimistic(chatId: number, userId: number): () => void {
  const before = useMembersStore.getState().byChat[chatId]?.members
  if (!before) return () => undefined
  const index = before.findIndex((m) => m.user.id === userId)
  if (index < 0) return () => undefined
  const removed = before[index]!
  patch(chatId, { members: before.filter((m) => m.user.id !== userId) })
  return () => {
    const current = useMembersStore.getState().byChat[chatId]?.members
    if (!current || current.some((m) => m.user.id === userId)) return
    const next = [...current]
    next.splice(Math.min(index, next.length), 0, removed)
    patch(chatId, { members: next })
  }
}

/** Забыть участников чата (вышел или удалили). */
export function forgetMembers(chatId: number): void {
  seqByChat.set(chatId, (seqByChat.get(chatId) ?? 0) + 1)
  useMembersStore.setState((s) => {
    if (!(chatId in s.byChat)) return s
    const byChat = { ...s.byChat }
    delete byChat[chatId]
    return { byChat }
  })
}

/** Забыть всех участников (выход из аккаунта). */
export function resetMembers(): void {
  for (const id of seqByChat.keys()) seqByChat.set(id, (seqByChat.get(id) ?? 0) + 1)
  useMembersStore.setState({ byChat: {} })
}
