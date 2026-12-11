// Хранилище чатов текущего пользователя: `Chat` по id и порядок списка.
//
// Источник истины — REST (`GET /api/chats`, `GET /api/chats/{id}`); живые события
// (`shared/realtime`) лишь ускоряют обновление. Все действия идемпотентны: повтор события
// или события после ответа REST ничего не портит. Экраны после своих REST-вызовов зовут
// upsertChat / removeChat — событие, пришедшее следом, ничего не изменит.
//
// Ответы REST не заменяют известное, а сливаются с ним (mergeChat): запоздавший ответ не
// откатывает события, применённые, пока он был в пути. Перечитывание первой страницы
// (refreshChats — после каждого `ready`) обновляет её чаты и не трогает остальные: чаты со
// страниц 2+ и пришедшие через ensureChat остаются, курсор и `hasMore` продолжают прежнюю
// пагинацию. Чат исчезает из списка по removeChat (`chat.removed`), resetChats или при
// перечитывании первой страницы: известный до её запроса чат, который по порядку попадает
// в диапазон пришедшей страницы, но в ней отсутствует, удалён на сервере (например, меня
// удалили из группы во время обрыва).
//
// Порядок событий и ответов отслеживается логическими моментами (`stamp`): у каждого
// запроса REST — момент запроса, у событий звонка, непрочитанных и удаления — момент
// применения. Ответ, запрошенный раньше события, его не откатывает:
// - `call` — не применяется, если запрошен раньше последнего `call.summary` / `ready.calls`;
// - чат, удалённый (removeChat или перечитывание) после запроса, ответ не возвращает;
//   вернуть его может только более поздний ответ или upsertChat без момента (события
//   `chat.created` / `chat.updated`, ответы REST экранов) — отметка удаления снимается;
// - непрочитанные, которые локально точно не посчитать, помечаются неточными: чат
//   перечитывается, пока ответ, запрошенный после последнего `message.new` / `chat.read`
//   этого чата, не даст точный счётчик (не больше MAX_UNREAD_REFETCHES подряд).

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

/** Логические моменты запросов REST и событий (см. шапку файла). */
let stamp = 0
/** Последнее событие звонка чата (`call.summary`, `ready.calls`). */
const callStampByChat = new Map<number, number>()
/** Последнее событие, изменившее непрочитанные чата (`message.new`, мой `chat.read`). */
const unreadStampByChat = new Map<number, number>()
/** Удалённые чаты: момент удаления. Ответ REST, запрошенный раньше, чат не возвращает. */
const removedAtByChat = new Map<number, number>()
/** Чаты с неточным счётчиком непрочитанных: сколько раз подряд уже перечитывались. */
const uncertainUnread = new Map<number, number>()
/** Предел перечитываний подряд для одного чата — защита от цикла. */
const MAX_UNREAD_REFETCHES = 3

interface MergeResult {
  chat: Chat
  /** Непрочитанные локально не посчитать — чат нужно перечитать (refetchChat). */
  refetch: boolean
}

/**
 * Сводит известное состояние чата с пришедшим. Последнее сообщение берётся из более
 * нового источника (больший id), указатели прочтения только растут. Непрочитанные:
 * - у известного последнее сообщение новее — его счётчик;
 * - последние сообщения совпадают — счётчик того, у кого новее мой указатель прочтения;
 * - у пришедшего последнее сообщение новее, а мой указатель старее известного — точно не
 *   посчитать: пока берётся счётчик пришедшего, счётчик помечается неточным;
 * - неточный счётчик заменяет только ответ, запрошенный после последнего события
 *   непрочитанных и не старее известного последнего сообщения; иначе он остаётся, а чат
 *   перечитывается ещё раз;
 * - прочитанный до последнего сообщения чат — 0 (и счётчик точный).
 * `requestedAt` — момент запроса REST; без него (события, ответы REST экранов) данные
 * считаются свежими.
 */
function mergeChat(prev: Chat | undefined, next: Chat, requestedAt?: number): MergeResult {
  if (!prev) return { chat: next, refetch: false }
  const id = next.id
  const merged: Chat = {
    ...next,
    my_last_read_message_id: Math.max(prev.my_last_read_message_id, next.my_last_read_message_id),
    others_last_read_message_id: Math.max(
      prev.others_last_read_message_id,
      next.others_last_read_message_id,
    ),
  }
  let refetch = false
  const prevLast = prev.last_message?.id ?? 0
  const nextLast = next.last_message?.id ?? 0
  const prevReadNewer = prev.my_last_read_message_id > next.my_last_read_message_id
  // Ответ запрошен раньше события, изменившего непрочитанные: его счётчик устарел.
  const unreadStale = requestedAt !== undefined && (unreadStampByChat.get(id) ?? 0) > requestedAt

  if (prevLast > nextLast) {
    merged.last_message = prev.last_message
    merged.unread_count = prev.unread_count
  } else if (prevLast === nextLast) {
    if (prevReadNewer || unreadStale) merged.unread_count = prev.unread_count
  } else if (prevReadNewer) {
    merged.unread_count = Math.max(0, next.unread_count)
    if (!uncertainUnread.has(id)) uncertainUnread.set(id, 0)
    refetch = true
  }

  if (uncertainUnread.has(id) && !refetch) {
    const exact = !unreadStale && prevLast <= nextLast && !prevReadNewer
    if (exact) {
      merged.unread_count = Math.max(0, next.unread_count)
      uncertainUnread.delete(id)
    } else {
      merged.unread_count = prev.unread_count
      refetch = true
    }
  }

  if (!merged.last_message || merged.my_last_read_message_id >= merged.last_message.id) {
    merged.unread_count = 0
    uncertainUnread.delete(id)
    refetch = false
  }
  if (refetch) {
    const attempts = uncertainUnread.get(id) ?? 0
    refetch = attempts < MAX_UNREAD_REFETCHES
    uncertainUnread.set(id, attempts + 1)
  }
  if (requestedAt !== undefined && (callStampByChat.get(id) ?? 0) > requestedAt) {
    merged.call = prev.call
  }
  return { chat: merged, refetch }
}

/**
 * Слить пришедшие чаты с известными; `removeIds` — удалить (с отметкой удаления). Чат,
 * удалённый после момента запроса `requestedAt`, не возвращается. Чаты, которым нужен
 * точный счётчик, перечитываются после записи в стор.
 */
function mergeChats(
  items: readonly Chat[],
  requestedAt?: number,
  removeIds: readonly number[] = [],
): void {
  putUsers(items.map((c) => c.peer))
  const byId = { ...useChatsStore.getState().byId }
  const toRefetch: number[] = []
  for (const item of items) {
    const removedAt = removedAtByChat.get(item.id)
    if (removedAt !== undefined) {
      if (requestedAt !== undefined && requestedAt < removedAt) continue
      removedAtByChat.delete(item.id)
    }
    const { chat, refetch } = mergeChat(byId[item.id], item, requestedAt)
    byId[item.id] = chat
    if (refetch) toRefetch.push(item.id)
  }
  for (const id of removeIds) {
    delete byId[id]
    markRemoved(id)
  }
  setChats(byId)
  for (const id of toRefetch) refetchChat(id)
}

/** Отметка удаления: ответы REST, запрошенные раньше, чат не вернут. */
function markRemoved(chatId: number): void {
  removedAtByChat.set(chatId, ++stamp)
  uncertainUnread.delete(chatId)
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

/**
 * Первая загрузка списка (и «Повторить» после ошибки): первая страница сливается с
 * известным, пагинация начинается заново. Повторный вызов отменяет предыдущую загрузку.
 */
export async function loadFirst(): Promise<void> {
  const started = ++generation
  pager?.reset()
  const current = makePager<Chat>((cursor, signal) =>
    api.chats.list({ cursor, limit: CHATS_PAGE_SIZE }, { signal }),
  )
  pager = current
  const requestedAt = ++stamp
  const { status } = useChatsStore.getState()
  // Перезагрузка готового списка (после обрыва связи) не прячет его за скелетонами.
  if (status !== 'ready') useChatsStore.setState({ status: 'loading', error: null })
  useChatsStore.setState({ loadingMore: false, moreError: null })
  try {
    const items = await current.next()
    if (started !== generation) return
    mergeChats(items, requestedAt)
    useChatsStore.setState({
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
  const requestedAt = ++stamp
  useChatsStore.setState({ loadingMore: true, moreError: null })
  try {
    const items = await current.next()
    if (started !== generation) return
    mergeChats(items, requestedAt)
    useChatsStore.setState({ loadingMore: false, hasMore: !current.done })
  } catch (err) {
    if (started !== generation) return
    useChatsStore.setState({
      loadingMore: false,
      moreError: isAborted(err) ? null : asError(err),
    })
  }
}

let refreshSeq = 0

/**
 * Известные чаты, которые сервер не вернул в первой странице, хотя по порядку они в её
 * диапазон попадают (выше последнего элемента; если страниц больше нет — все). Порядок
 * сервера чат может только поднять (новое сообщение), поэтому такой чат удалён для меня.
 */
function missingFromPage(
  before: Record<number, Chat>,
  items: readonly Chat[],
  hasMore: boolean,
): number[] {
  const returned = new Set(items.map((c) => c.id))
  const last = items.at(-1)
  return Object.values(before)
    .filter((chat) => !returned.has(chat.id))
    .filter((chat) => !hasMore || (last !== undefined && compareChats(chat, last) < 0))
    .map((chat) => chat.id)
}

/**
 * Перечитать первую страницу после `ready` (вход, восстановление связи): пропущенные
 * сообщения, непрочитанные и звонки приходят слиянием, загруженный хвост и курсор
 * пагинации остаются. Список, который ещё грузится, загружается заново; не начатый или
 * с ошибкой первой загрузки — не трогается (его загрузит экран или «Повторить»).
 */
export async function refreshChats(): Promise<void> {
  const { status } = useChatsStore.getState()
  if (status === 'loading') return loadFirst()
  if (status !== 'ready') return
  const started = generation
  const seq = ++refreshSeq
  const requestedAt = ++stamp
  // Только чаты, известные до запроса: созданные позже сервер мог ещё не вернуть.
  const before = useChatsStore.getState().byId
  try {
    const page = await api.chats.list({ limit: CHATS_PAGE_SIZE })
    if (started !== generation || seq !== refreshSeq) return
    mergeChats(
      page.items,
      requestedAt,
      missingFromPage(before, page.items, page.next_cursor !== null),
    )
  } catch (err) {
    if (!isAborted(err)) console.warn('[chats] failed to refresh chat list', err)
  }
}

// ——— Изменения ———

/** Добавить или обновить чат (ответ REST, `chat.created`, `chat.updated`). */
export function upsertChat(chat: Chat): void {
  mergeChats([chat])
}

/** Убрать чат из списка (`chat.removed`, выход из группы). */
export function removeChat(chatId: number): void {
  markRemoved(chatId)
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
  const requestedAt = ++stamp
  const request = api.chats
    .get(chatId)
    .then((chat) => {
      if (started === generation) mergeChats([chat], requestedAt)
      return useChatsStore.getState().byId[chatId] ?? chat
    })
    .finally(() => ensuring.delete(chatId))
  ensuring.set(chatId, request)
  return request
}

/** Перечитать чат с сервера (например, когда непрочитанные нельзя вычислить локально). */
function refetchChat(chatId: number): void {
  const started = generation
  const requestedAt = ++stamp
  api.chats
    .get(chatId)
    .then((chat) => {
      if (started === generation) mergeChats([chat], requestedAt)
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
    unreadStampByChat.set(c.id, ++stamp)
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
  unreadStampByChat.set(chatId, ++stamp)
  if (readAll) uncertainUnread.delete(chatId)
  patchChat(chatId, (c) => ({
    ...c,
    my_last_read_message_id: lastReadId,
    unread_count: readAll ? 0 : c.unread_count,
  }))
  if (!readAll) refetchChat(chatId)
}

/**
 * Идущие звонки из `ready.calls` — полный список: у чатов, которых в нём нет, звонок
 * снимается (иначе «Идёт звонок» залипает после обрыва).
 */
export function applyCalls(calls: readonly S['CallSummary'][]): void {
  const byChat = new Map(calls.map((c) => [c.chat_id, c]))
  for (const chat of Object.values(useChatsStore.getState().byId)) {
    applyCall(chat.id, byChat.get(chat.id) ?? null)
  }
}

/** Идущий звонок в чате (`call.summary`); null — звонок закончился. */
export function applyCall(chatId: number, call: S['CallSummary'] | null): void {
  callStampByChat.set(chatId, ++stamp)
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
  callStampByChat.clear()
  unreadStampByChat.clear()
  removedAtByChat.clear()
  uncertainUnread.clear()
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
