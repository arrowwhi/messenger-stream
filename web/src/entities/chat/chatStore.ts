// Хранилище чатов текущего пользователя: `Chat` по id и порядок списка.
//
// Источник истины — REST (`GET /api/chats`, `GET /api/chats/{id}`); живые события
// (`shared/realtime`) лишь ускоряют обновление. Все действия идемпотентны: повтор события
// или события после ответа REST ничего не портит. Экраны после своих REST-вызовов зовут
// upsertChat / removeChat — событие, пришедшее следом, ничего не изменит.

import { create } from 'zustand'
import { api, isAborted, makePager, type ApiError, type Pager, type S } from '@/api'
import { putUsers } from '@/entities/user'

type Chat = S['Chat']

/** Размер страницы списка чатов. */
export const CHATS_PAGE_SIZE = 50

export type ChatsStatus = 'idle' | 'loading' | 'ready' | 'error'

export interface ChatsState {
  byId: Record<number, Chat>
  /** Порядок списка — как у сервера (см. compareChats). */
  order: number[]
  /** Первая загрузка: idle — не начиналась; error — не удалась, списка нет. */
  status: ChatsStatus
  error: ApiError | null
  /** Есть следующие страницы. */
  hasMore: boolean
  loadingMore: boolean
  /** Ошибка подгрузки следующей страницы (список остаётся). */
  moreError: ApiError | null
}

const INITIAL: ChatsState = {
  byId: {},
  order: [],
  status: 'idle',
  error: null,
  hasMore: false,
  loadingMore: false,
  moreError: null,
}

export const useChatsStore = create<ChatsState>()(() => ({ ...INITIAL }))

/**
 * Порядок `GET /api/chats`: по убыванию id последнего сообщения; чаты без сообщений —
 * сверху, по убыванию даты создания (при равенстве — по убыванию id).
 */
export function compareChats(a: Chat, b: Chat): number {
  if (a.last_message === null && b.last_message === null) {
    return b.created_at.localeCompare(a.created_at) || b.id - a.id
  }
  if (a.last_message === null) return -1
  if (b.last_message === null) return 1
  return b.last_message.id - a.last_message.id
}

function sortedIds(byId: Record<number, Chat>): number[] {
  return Object.values(byId)
    .sort(compareChats)
    .map((c) => c.id)
}

function asError(err: unknown): ApiError {
  return err as ApiError
}

/**
 * Сводит известное состояние чата с пришедшим. Последнее сообщение и непрочитанные
 * берутся из более нового источника (больший id последнего сообщения), указатели
 * прочтения только растут — так запоздавший ответ REST не откатывает событие.
 */
function mergeChat(prev: Chat | undefined, next: Chat): Chat {
  if (!prev) return next
  const merged: Chat = {
    ...next,
    my_last_read_message_id: Math.max(prev.my_last_read_message_id, next.my_last_read_message_id),
    others_last_read_message_id: Math.max(
      prev.others_last_read_message_id,
      next.others_last_read_message_id,
    ),
  }
  const prevLast = prev.last_message?.id ?? 0
  const nextLast = next.last_message?.id ?? 0
  if (prevLast > nextLast) {
    merged.last_message = prev.last_message
    merged.unread_count = prev.unread_count
  }
  return merged
}

function setChats(byId: Record<number, Chat>): void {
  useChatsStore.setState({ byId, order: sortedIds(byId) })
}

/** Изменить один известный чат; неизвестный — ничего. */
function patchChat(chatId: number, fn: (chat: Chat) => Chat | null): void {
  const { byId } = useChatsStore.getState()
  const chat = byId[chatId]
  if (!chat) return
  const next = fn(chat)
  if (!next || next === chat) return
  const nextById = { ...byId, [chatId]: next }
  // Порядок зависит только от последнего сообщения (и даты создания, которая не меняется).
  if (chat.last_message?.id !== next.last_message?.id) setChats(nextById)
  else useChatsStore.setState({ byId: nextById })
}

// ——— Загрузка списка ———

let pager: Pager<Chat> | null = null
/** Поколение загрузки: ответ, начатый до loadFirst()/resetChats(), отбрасывается. */
let generation = 0

/** Первая страница: заменяет список. Повторный вызов отменяет предыдущую загрузку. */
export async function loadFirst(): Promise<void> {
  const started = ++generation
  pager?.reset()
  const current = makePager<Chat>((cursor, signal) =>
    api.chats.list({ cursor, limit: CHATS_PAGE_SIZE }, { signal }),
  )
  pager = current
  const { status } = useChatsStore.getState()
  // Перезагрузка готового списка (после обрыва связи) не прячет его за скелетонами.
  if (status !== 'ready') useChatsStore.setState({ status: 'loading', error: null })
  useChatsStore.setState({ loadingMore: false, moreError: null })
  try {
    const items = await current.next()
    if (started !== generation) return
    putUsers(items.map((c) => c.peer))
    const byId: Record<number, Chat> = {}
    for (const chat of items) byId[chat.id] = chat
    useChatsStore.setState({
      byId,
      order: sortedIds(byId),
      status: 'ready',
      error: null,
      hasMore: !current.done,
    })
  } catch (err) {
    if (started !== generation || isAborted(err)) return
    // Список уже показан — оставляем его, ошибка обновления не прячет данные.
    if (useChatsStore.getState().status === 'ready') {
      console.warn('[chats] failed to refresh chat list', err)
      return
    }
    useChatsStore.setState({ status: 'error', error: asError(err) })
  }
}

/** Следующая страница списка (без дублей). Ничего не делает, если страниц больше нет. */
export async function loadMore(): Promise<void> {
  const state = useChatsStore.getState()
  const current = pager
  if (!current || state.status !== 'ready' || !state.hasMore || state.loadingMore) return
  const started = generation
  useChatsStore.setState({ loadingMore: true, moreError: null })
  try {
    const items = await current.next()
    if (started !== generation) return
    putUsers(items.map((c) => c.peer))
    const byId = { ...useChatsStore.getState().byId }
    for (const chat of items) byId[chat.id] = mergeChat(byId[chat.id], chat)
    setChats(byId)
    useChatsStore.setState({ loadingMore: false, hasMore: !current.done })
  } catch (err) {
    if (started !== generation) return
    useChatsStore.setState({
      loadingMore: false,
      moreError: isAborted(err) ? null : asError(err),
    })
  }
}

// ——— Изменения ———

/** Добавить или обновить чат (ответ REST, `chat.created`, `chat.updated`). */
export function upsertChat(chat: Chat): void {
  putUsers([chat.peer])
  const { byId } = useChatsStore.getState()
  setChats({ ...byId, [chat.id]: mergeChat(byId[chat.id], chat) })
}

/** Убрать чат из списка (`chat.removed`, выход из группы). */
export function removeChat(chatId: number): void {
  const { byId } = useChatsStore.getState()
  if (!byId[chatId]) return
  const next = { ...byId }
  delete next[chatId]
  setChats(next)
}

const ensuring = new Map<number, Promise<Chat>>()

/**
 * Чат из хранилища или с сервера (`GET /api/chats/{id}`, затем upsertChat). Параллельные
 * вызовы для одного чата делят запрос. Ошибки — ApiError (например, `not_found`).
 */
export function ensureChat(chatId: number): Promise<Chat> {
  const known = useChatsStore.getState().byId[chatId]
  if (known) return Promise.resolve(known)
  const pending = ensuring.get(chatId)
  if (pending) return pending
  const started = generation
  const request = api.chats
    .get(chatId)
    .then((chat) => {
      if (started === generation) upsertChat(chat)
      return useChatsStore.getState().byId[chatId] ?? chat
    })
    .finally(() => ensuring.delete(chatId))
  ensuring.set(chatId, request)
  return request
}

/** Перечитать чат с сервера (например, когда непрочитанные нельзя вычислить локально). */
function refetchChat(chatId: number): void {
  const started = generation
  api.chats
    .get(chatId)
    .then((chat) => {
      if (started === generation) upsertChat(chat)
    })
    .catch((err: unknown) => {
      if (!isAborted(err)) console.warn('[chats] failed to refresh chat', err)
    })
}

/**
 * Новое сообщение (`message.new` или ответ на отправку): последнее сообщение — только
 * если id больше известного; непрочитанные +1, если автор не я. Неизвестный чат
 * загружается целиком (ensureChat) — в ответе сообщение уже учтено.
 */
export function applyMessage(message: S['Message'], meId: number | null): void {
  const chat = useChatsStore.getState().byId[message.chat_id]
  if (!chat) {
    ensureChat(message.chat_id).catch((err: unknown) => {
      if (!isAborted(err)) console.warn('[chats] failed to load chat', err)
    })
    return
  }
  patchChat(message.chat_id, (c) => {
    if (c.last_message && c.last_message.id >= message.id) return null
    const fromOther = message.author_id !== meId
    const unread = fromOther && message.id > c.my_last_read_message_id
    return {
      ...c,
      last_message: message,
      unread_count: unread ? c.unread_count + 1 : c.unread_count,
    }
  })
}

/**
 * Указатель прочтения вырос (`chat.read` или ответ на отметку прочтения).
 * Мой: если прочитано до последнего сообщения — непрочитанных 0, иначе чат
 * перечитывается с сервера (сколько осталось, локально не посчитать). Чужой:
 * `others_last_read_message_id` — галочки «прочитано».
 */
export function applyRead(
  chatId: number,
  userId: number,
  lastReadId: number,
  meId: number | null,
): void {
  const chat = useChatsStore.getState().byId[chatId]
  if (!chat) return
  if (userId !== meId) {
    patchChat(chatId, (c) =>
      lastReadId > c.others_last_read_message_id
        ? { ...c, others_last_read_message_id: lastReadId }
        : null,
    )
    return
  }
  if (lastReadId <= chat.my_last_read_message_id) return
  const readAll = !chat.last_message || lastReadId >= chat.last_message.id
  patchChat(chatId, (c) => ({
    ...c,
    my_last_read_message_id: lastReadId,
    unread_count: readAll ? 0 : c.unread_count,
  }))
  if (!readAll) refetchChat(chatId)
}

/** Идущий звонок в чате (`call.summary`, `ready.calls`); null — звонок закончился. */
export function applyCall(chatId: number, call: S['CallSummary'] | null): void {
  patchChat(chatId, (c) => {
    if (c.call === null && call === null) return null
    if (c.call && call && JSON.stringify(c.call) === JSON.stringify(call)) return null
    return { ...c, call }
  })
}

/** Сбросить хранилище (выход из аккаунта): незавершённые загрузки отбрасываются. */
export function resetChats(): void {
  generation++
  pager?.reset()
  pager = null
  ensuring.clear()
  useChatsStore.setState({ ...INITIAL })
}

// ——— Селекторы ———

/** Чат без подписки. */
export function getChat(chatId: number): Chat | undefined {
  return useChatsStore.getState().byId[chatId]
}

/** Чат с подпиской; undefined — его нет в хранилище (см. ensureChat). */
export function useChat(chatId: number | null | undefined): Chat | undefined {
  return useChatsStore((s) => (chatId == null ? undefined : s.byId[chatId]))
}

/** Id чатов в порядке списка. */
export function useChatIds(): number[] {
  return useChatsStore((s) => s.order)
}
