// Сообщения открытого чата: окно истории, его края, неотправленные сообщения.
//
// Окно — непрерывный кусок истории `items` по возрастанию id. Оно может быть оторвано
// от конца (`hasMoreAfter`): так открывается чат с непрочитанными (`around`) и так же
// работает переход к цитате (`jumpTo`). Пока окно оторвано, новые сообщения в него не
// вставляются — их покажет догрузка вниз или «вниз» (`jumpToLatest`).
//
// Пока окно грузится (открытие, «вниз»), пришедшие сообщения этого чата копятся и
// вливаются в окно после загрузки, если оно встало у конца.
//
// Неотправленные (`pending`) лежат отдельно по чатам и в ленте всегда идут в конце,
// в порядке ввода. Неотправленное снимается, только когда сообщение с его `client_id`
// попало в окно — откуда угодно: ответ REST, `message.new`, загрузка истории. Отправку
// ведёт features/send-message, здесь — только состояние.

import { create } from 'zustand'
import { api, historyEdges, isAborted, isApiError, mergeById, type S } from '@/api'
import { withFreshReactions } from '../lib/reactions'
import type { ConversationStatus, EdgeStatus, PendingMessage } from './types'

/** Размер страницы истории. */
export const PAGE_SIZE = 50
/** Страница перечитывания реакций окна (максимум контракта). */
const REFRESH_PAGE_SIZE = 100

export interface OpenParams {
  /** `Chat.unread_count`: если > 0 — открыть окно вокруг указателя прочтения. */
  unreadCount: number
  /** `Chat.my_last_read_message_id`. */
  myLastReadId: number
}

/**
 * Итог перехода к сообщению: `ok` — оно в окне; `missing` — сервер его не вернул (окно
 * не меняется); `error` — загрузка не удалась; `aborted` — переход отменён (открыт другой
 * чат, «вниз», новый переход).
 */
export type JumpResult = 'ok' | 'missing' | 'error' | 'aborted'

export interface ConversationState {
  chatId: number | null
  status: ConversationStatus
  /** Ошибка открытия (для `error`). */
  error: unknown
  items: S['Message'][]
  hasMoreBefore: boolean
  hasMoreAfter: boolean
  olderStatus: EdgeStatus
  newerStatus: EdgeStatus
  /** Указатель прочтения на момент открытия (разделитель «Непрочитанные»); null — без него. */
  unreadAfterId: number | null
  /** Счётчик замен окна целиком (открытие, «вниз»): лента по нему решает, куда прокрутить. */
  windowSeq: number
  /** Неотправленные по чатам, в порядке ввода. */
  pending: Record<number, PendingMessage[]>
  /** Последний запрос не дошёл до сервера (`network`); сбрасывается первым удачным. */
  networkDown: boolean
  /** Переход к цитате грузит окно `around` (окно пока прежнее). */
  jumping: boolean
}

export interface ConversationActions {
  open(chatId: number, params: OpenParams): Promise<void>
  /** Повторить открытие после ошибки. */
  retryOpen(): Promise<void>
  close(): void
  loadOlder(): Promise<void>
  loadNewer(): Promise<void>
  /** Заменить окно последними сообщениями (окно оторвано от конца). */
  jumpToLatest(): Promise<void>
  /**
   * Перейти к сообщению (цитата): если его нет в окне — заменить окно на `around=<id>`.
   * Окно при этом обычно отрывается от конца; вернуться — `jumpToLatest`. Окно
   * заменяется, только если оригинал найден; при `missing` / `error` текущее окно и его
   * загрузки не трогаются.
   */
  jumpTo(messageId: number): Promise<JumpResult>
  /**
   * После восстановления связи: догрузить новое, пока `has_more_after`, и перечитать
   * реакции уже загруженных сообщений окна (PROTOCOL: они меняют старые сообщения).
   */
  catchUp(): Promise<void>
  /**
   * Сообщение пришло (ответ REST или `message.new`). Окно этого чата у конца — вставляет
   * его и снимает неотправленное с тем же `client_id`; окно грузится — откладывает до конца
   * загрузки; иначе своё неотправленное помечает `sent` (сервер принял, повторять не нужно).
   */
  receive(message: S['Message'], meId: number): void
  /** Реакции сообщения изменились (`message.reaction`). */
  setReactions(chatId: number, messageId: number, reactions: S['Reaction'][]): void
  /** Чат стал недоступен (`chat.removed`, 404). */
  markUnavailable(chatId: number): void
  addPending(message: PendingMessage): void
  updatePending(chatId: number, clientId: string, patch: Partial<PendingMessage>): void
  removePending(chatId: number, clientId: string): void
  setNetworkDown(down: boolean): void
}

const initialWindow = {
  chatId: null,
  status: 'idle',
  error: null,
  items: [],
  hasMoreBefore: false,
  hasMoreAfter: false,
  olderStatus: 'idle',
  newerStatus: 'idle',
  unreadAfterId: null,
} satisfies Partial<ConversationState>

/** Чат недоступен: его нет или мы больше не участник. */
function isUnavailableError(e: unknown): boolean {
  return isApiError(e, 'not_found') || isApiError(e, 'forbidden')
}

export const useConversationStore = create<ConversationState & ConversationActions>()((
  set,
  get,
) => {
  // Отмена запросов окна: новое открытие или «вниз» отменяет всё, что шло по старому окну.
  let controller = new AbortController()
  let lastOpen: { chatId: number; params: OpenParams } | null = null

  /** Окно загружается целиком (открытие, «вниз»): сообщения копятся в `buffered`. */
  let loadingWindow = false
  let buffered: S['Message'][] = []

  /** Загрузка окна для перехода к цитате (`jumpTo`): своя отмена, окно не трогает. */
  let jumpController = new AbortController()
  /** Сообщения открытого чата, пришедшие, пока `jumpTo` грузит окно. */
  let jumpSeen: S['Message'][] | null = null

  const restart = () => {
    jumpController.abort()
    jumpSeen = null
    if (get().jumping) set({ jumping: false })
    controller.abort()
    controller = new AbortController()
    loadingWindow = false
    buffered = []
    lastFailed = null
    return controller.signal
  }

  /** Снять неотправленные открытого чата, которые уже есть в окне. */
  const pruneDelivered = () => {
    const { chatId, items, pending } = get()
    if (chatId === null) return
    const list = pending[chatId]
    if (!list?.length) return
    const delivered = new Set<string>()
    for (const m of items) if (m.client_id) delivered.add(m.client_id)
    const rest = list.filter((p) => !delivered.has(p.clientId))
    if (rest.length === list.length) return
    set((st) => {
      const next = { ...st.pending }
      if (rest.length) next[chatId] = rest
      else delete next[chatId]
      return { pending: next }
    })
  }

  /** Своё неотправленное принято сервером, но окна для него нет. */
  const markSent = (message: S['Message'], meId: number) => {
    if (message.author_id !== meId || !message.client_id) return
    get().updatePending(message.chat_id, message.client_id, {
      status: 'sent',
      error: undefined,
    })
  }

  /**
   * Новое окно получено. Если оно у конца — влить накопленное за время загрузки; если
   * сервер говорит, что после него есть ещё (последняя страница успела устареть), —
   * догрузить хвост.
   */
  const settleWindow = async (chatId: number, signal: AbortSignal, latest: boolean) => {
    const pendingBuffer = buffered
    loadingWindow = false
    buffered = []
    if (!get().hasMoreAfter && pendingBuffer.length) {
      set((st) => ({ items: mergeById(st.items, pendingBuffer) }))
    }
    pruneDelivered()
    if (latest && get().hasMoreAfter) await loadTail(chatId, signal)
  }

  /** Догрузить новое после последнего в окне, пока сервер говорит, что есть ещё. */
  const loadTail = async (chatId: number, signal: AbortSignal) => {
    for (;;) {
      const last = get().items.at(-1)
      try {
        const page = await api.messages.list(
          chatId,
          last ? { after: last.id, limit: PAGE_SIZE } : { limit: PAGE_SIZE },
          { signal },
        )
        if (signal.aborted) return
        noteSuccess()
        set((st) => ({ items: mergeById(st.items, page.items), hasMoreAfter: page.has_more_after }))
        pruneDelivered()
        if (!page.has_more_after || page.items.length === 0) return
      } catch (e) {
        if (isAborted(e) || signal.aborted) return
        noteError(e, () => (get().hasMoreAfter ? get().loadNewer() : get().catchUp()))
        if (isUnavailableError(e)) get().markUnavailable(chatId)
        return
      }
    }
  }

  /**
   * Перечитать реакции сообщений окна: страницы `after` от первого id до последнего,
   * у уже загруженных сообщений заменяются только `reactions` — состав окна, порядок,
   * края и буфер не трогаются, поэтому и прокрутка не сдвигается. Отменяется вместе с
   * окном (`restart`). Ошибка не критична — тишина: реакции обновит следующий `ready`
   * или событие `message.reaction`.
   */
  const refreshReactions = async (chatId: number, signal: AbortSignal) => {
    const items = get().items
    const first = items[0]
    const last = items.at(-1)
    if (!first || !last) return
    let cursor = first.id - 1
    for (;;) {
      let page: S['MessagePage']
      try {
        page = await api.messages.list(
          chatId,
          { after: cursor, limit: REFRESH_PAGE_SIZE },
          { signal },
        )
      } catch {
        return
      }
      if (signal.aborted || get().chatId !== chatId) return
      const fresh = page.items.filter((m) => m.id <= last.id)
      set((st) => {
        const next = withFreshReactions(st.items, fresh)
        return next === st.items ? st : { items: next as S['Message'][] }
      })
      const tail = page.items.at(-1)
      if (!page.has_more_after || !tail || tail.id >= last.id) return
      cursor = tail.id
    }
  }

  /** Последний запрос окна, не дошедший до сервера: повторяется, когда сеть вернулась. */
  let lastFailed: (() => Promise<void>) | null = null

  /** Ошибка запроса окна: отмена — тишина, network — флаг «нет связи» и запомнить повтор. */
  const noteError = (e: unknown, retry: () => Promise<void>) => {
    if (!isApiError(e, 'network')) return
    lastFailed = retry
    set({ networkDown: true })
  }

  const noteSuccess = () => {
    lastFailed = null
    if (get().networkDown) set({ networkDown: false })
  }

  // Браузер сообщил, что сеть вернулась: снять «нет связи» и повторить упавший запрос окна.
  // Иначе баннер висел бы до следующего запроса, которого может и не быть.
  if (typeof window !== 'undefined') {
    window.addEventListener('online', () => {
      const retry = lastFailed
      lastFailed = null
      if (get().networkDown) set({ networkDown: false })
      if (retry) void retry()
    })
  }

  return {
    ...initialWindow,
    windowSeq: 0,
    pending: {},
    networkDown: false,
    jumping: false,

    async open(chatId, params) {
      lastOpen = { chatId, params }
      const signal = restart()
      loadingWindow = true
      const unreadAfterId = params.unreadCount > 0 ? params.myLastReadId : null
      set({ ...initialWindow, chatId, status: 'loading', unreadAfterId })
      try {
        const page = await api.messages.list(
          chatId,
          unreadAfterId !== null
            ? { around: unreadAfterId, limit: PAGE_SIZE }
            : { limit: PAGE_SIZE },
          { signal },
        )
        if (signal.aborted) return
        noteSuccess()
        set((s) => ({
          status: 'ready',
          items: page.items,
          hasMoreBefore: page.has_more_before,
          hasMoreAfter: page.has_more_after,
          windowSeq: s.windowSeq + 1,
        }))
        // Открытие вокруг непрочитанных оставляет окно оторванным намеренно.
        await settleWindow(chatId, signal, unreadAfterId === null)
      } catch (e) {
        if (isAborted(e) || signal.aborted) return
        loadingWindow = false
        buffered = []
        noteError(e, () => get().retryOpen())
        if (isUnavailableError(e)) set({ status: 'unavailable', error: e })
        else set({ status: 'error', error: e })
      }
    },

    async retryOpen() {
      if (lastOpen) await get().open(lastOpen.chatId, lastOpen.params)
    },

    close() {
      restart()
      lastOpen = null
      set({ ...initialWindow })
    },

    async loadOlder() {
      const { chatId, status, items, hasMoreBefore, hasMoreAfter, olderStatus } = get()
      if (chatId === null || status !== 'ready' || olderStatus === 'loading') return
      const { older } = historyEdges(items, {
        has_more_before: hasMoreBefore,
        has_more_after: hasMoreAfter,
      })
      if (!older) return
      const signal = controller.signal
      set({ olderStatus: 'loading' })
      try {
        const page = await api.messages.list(chatId, { ...older, limit: PAGE_SIZE }, { signal })
        if (signal.aborted) return
        noteSuccess()
        set((s) => ({
          items: mergeById(s.items, page.items),
          hasMoreBefore: page.has_more_before,
          olderStatus: 'idle',
        }))
      } catch (e) {
        if (isAborted(e) || signal.aborted) return
        noteError(e, () => get().loadOlder())
        set({ olderStatus: 'error' })
      }
    },

    async loadNewer() {
      const { chatId, status, items, hasMoreBefore, hasMoreAfter, newerStatus } = get()
      if (chatId === null || status !== 'ready' || newerStatus === 'loading') return
      const { newer } = historyEdges(items, {
        has_more_before: hasMoreBefore,
        has_more_after: hasMoreAfter,
      })
      if (!newer) return
      const signal = controller.signal
      set({ newerStatus: 'loading' })
      try {
        const page = await api.messages.list(chatId, { ...newer, limit: PAGE_SIZE }, { signal })
        if (signal.aborted) return
        noteSuccess()
        set((s) => ({
          items: mergeById(s.items, page.items),
          hasMoreAfter: page.has_more_after,
          newerStatus: 'idle',
        }))
        pruneDelivered()
      } catch (e) {
        if (isAborted(e) || signal.aborted) return
        noteError(e, () => get().loadNewer())
        set({ newerStatus: 'error' })
      }
    },

    async jumpToLatest() {
      const { chatId, status } = get()
      if (chatId === null || status !== 'ready') return
      const signal = restart()
      loadingWindow = true
      set({ newerStatus: 'loading' })
      try {
        const page = await api.messages.list(chatId, { limit: PAGE_SIZE }, { signal })
        if (signal.aborted) return
        noteSuccess()
        set((s) => ({
          items: page.items,
          hasMoreBefore: page.has_more_before,
          hasMoreAfter: page.has_more_after,
          olderStatus: 'idle',
          newerStatus: 'idle',
          windowSeq: s.windowSeq + 1,
        }))
        await settleWindow(chatId, signal, true)
      } catch (e) {
        if (isAborted(e) || signal.aborted) return
        loadingWindow = false
        buffered = []
        noteError(e, () => get().jumpToLatest())
        set({ newerStatus: 'error' })
      }
    },

    async jumpTo(messageId) {
      const { chatId, status, items } = get()
      if (chatId === null || status !== 'ready') return 'aborted'
      if (items.some((m) => m.id === messageId)) return 'ok'
      // Окно `around` грузится своим контроллером: пока не ясно, что оригинал найден,
      // текущая работа окна (буфер, догрузка краёв) не трогается.
      jumpController.abort()
      const own = new AbortController()
      jumpController = own
      const windowSignal = controller.signal
      const seen: S['Message'][] = []
      jumpSeen = seen
      set({ jumping: true })
      const stop = () => {
        if (jumpSeen === seen) jumpSeen = null
        // Индикатор снимает только последний переход (прежний отменён новым).
        if (jumpController === own) set({ jumping: false })
      }
      try {
        const page = await api.messages.list(
          chatId,
          { around: messageId, limit: PAGE_SIZE },
          { signal: own.signal },
        )
        stop()
        if (own.signal.aborted || windowSignal.aborted || get().chatId !== chatId) {
          return 'aborted'
        }
        noteSuccess()
        if (!page.items.some((m) => m.id === messageId)) return 'missing'
        // Оригинал найден — только теперь окно заменяется, прежняя работа отменяется.
        const signal = restart()
        const last = page.items.at(-1)
        // Окно у конца: пришедшее во время загрузки, но позже страницы, — в окно.
        const later = !page.has_more_after && last ? seen.filter((m) => m.id > last.id) : []
        set((s) => ({
          items: later.length ? mergeById(page.items, later) : page.items,
          hasMoreBefore: page.has_more_before,
          hasMoreAfter: page.has_more_after,
          olderStatus: 'idle',
          newerStatus: 'idle',
          windowSeq: s.windowSeq + 1,
        }))
        await settleWindow(chatId, signal, false)
        return 'ok'
      } catch (e) {
        stop()
        if (isAborted(e) || own.signal.aborted || windowSignal.aborted) return 'aborted'
        if (isApiError(e, 'not_found')) return 'missing'
        // Сеть — флаг «нет связи», но повтор окна не подменяем: переход повторит пользователь.
        if (isApiError(e, 'network')) set({ networkDown: true })
        return 'error'
      }
    },

    async catchUp() {
      const { chatId, status } = get()
      if (chatId === null) return
      if (status === 'error') {
        await get().retryOpen()
        return
      }
      if (status !== 'ready' || loadingWindow) return
      const signal = controller.signal
      // Реакции — по окну на момент восстановления; хвост, догруженный ниже, уже свежий.
      const reactions = refreshReactions(chatId, signal)
      if (get().hasMoreAfter) {
        await reactions
        return
      }
      // Пока хвост догружается страницами, `hasMoreAfter` может быть true, и `receive`
      // не вставил бы пришедшее по WS — копим его и вливаем в конце, как при открытии.
      loadingWindow = true
      buffered = []
      await loadTail(chatId, signal)
      if (!signal.aborted) await settleWindow(chatId, signal, false)
      await reactions
    },

    receive(message, meId) {
      const { chatId, status, hasMoreAfter } = get()
      if (message.chat_id === chatId) {
        jumpSeen?.push(message)
        if (loadingWindow) {
          buffered.push(message)
          markSent(message, meId)
          return
        }
        if (status === 'ready' && !hasMoreAfter) {
          set((s) => ({ items: mergeById(s.items, [message]) }))
          pruneDelivered()
          return
        }
      }
      markSent(message, meId)
    },

    setReactions(chatId, messageId, reactions) {
      if (get().chatId !== chatId) return
      set((s) => {
        const index = s.items.findIndex((m) => m.id === messageId)
        if (index < 0) return s
        const items = s.items.slice()
        items[index] = { ...items[index]!, reactions }
        return { items }
      })
    },

    markUnavailable(chatId) {
      if (get().chatId !== chatId) return
      restart()
      set({ status: 'unavailable', items: [] })
    },

    addPending(message) {
      set((s) => ({
        pending: {
          ...s.pending,
          [message.chatId]: [...(s.pending[message.chatId] ?? []), message],
        },
      }))
    },

    updatePending(chatId, clientId, patch) {
      set((s) => {
        const list = s.pending[chatId]
        if (!list?.some((p) => p.clientId === clientId)) return s
        return {
          pending: {
            ...s.pending,
            [chatId]: list.map((p) => (p.clientId === clientId ? { ...p, ...patch } : p)),
          },
        }
      })
    },

    removePending(chatId, clientId) {
      set((s) => {
        const list = s.pending[chatId]
        if (!list?.some((p) => p.clientId === clientId)) return s
        const next = list.filter((p) => p.clientId !== clientId)
        const pending = { ...s.pending }
        if (next.length) pending[chatId] = next
        else delete pending[chatId]
        return { pending }
      })
    },

    setNetworkDown(down) {
      if (get().networkDown !== down) set({ networkDown: down })
    },
  }
})

const NO_PENDING: PendingMessage[] = []

/** Неотправленные сообщения чата в порядке ввода. */
export function usePendingMessages(chatId: number | null): PendingMessage[] {
  return useConversationStore((s) =>
    chatId === null ? NO_PENDING : (s.pending[chatId] ?? NO_PENDING),
  )
}

/** Состояние стора вне React (для отправки и событий). */
export const getConversation = () => useConversationStore.getState()
