// Отметка «прочитано» по тому, что пользователь действительно видел.
//
// Лента помечает чужие сообщения атрибутом `data-read-id`. Сообщение считается
// показанным, если не меньше половины его (или половины высоты ленты — для длинных)
// видно в ленте, вкладка видима и окно в фокусе. Максимальный показанный id больше
// указателя уходит в `api.read.mark` не чаще раза в секунду (последнее значение —
// в конце интервала) и только с ростом. После ответа — `applyRead` в стор чатов.

import { useEffect, useRef, type RefObject } from 'react'
import { api } from '@/api'
import { applyRead, getChat } from '@/entities/chat'

/** Не чаще одного запроса за столько миллисекунд. */
const MARK_INTERVAL_MS = 1000
const THRESHOLDS = [0, 0.25, 0.5, 0.75, 1]

/** Атрибут, по которому лента отмечает сообщения для учёта прочтения. */
export const READ_ID_ATTR = 'data-read-id'

function attentive(): boolean {
  return document.visibilityState === 'visible' && document.hasFocus()
}

function shown(entry: IntersectionObserverEntry): boolean {
  if (!entry.isIntersecting) return false
  const rootHeight = entry.rootBounds?.height ?? window.innerHeight
  const need = Math.min(entry.boundingClientRect.height, rootHeight) * 0.5
  return entry.intersectionRect.height >= need
}

/**
 * Следит за чужими сообщениями в `rootRef` и двигает указатель прочтения.
 * `contentKey` меняется, когда меняется набор строк ленты (пересканировать узлы).
 */
export function useReadTracking(
  rootRef: RefObject<HTMLElement | null>,
  chatId: number,
  meId: number,
  contentKey: unknown,
): void {
  // Общее для перезапусков эффекта сканирования: видимые id и состояние отправки.
  const state = useRef({
    visible: new Set<number>(),
    sent: 0,
    want: 0,
    lastAt: 0,
    timer: undefined as ReturnType<typeof setTimeout> | undefined,
    observer: null as IntersectionObserver | null,
  })

  // Сброс при смене чата и общий цикл отправки.
  useEffect(() => {
    const s = state.current
    s.visible = new Set()
    s.sent = 0
    s.want = 0

    const pointer = () => Math.max(s.sent, getChat(chatId)?.my_last_read_message_id ?? 0)

    const flush = () => {
      s.timer = undefined
      const id = s.want
      if (id <= pointer()) return
      const before = s.sent
      s.sent = id
      s.lastAt = Date.now()
      api.read
        .mark(chatId, { message_id: id })
        .then(() => applyRead(chatId, meId, id, meId))
        .catch(() => {
          // Не вышло — дадим следующему показу попробовать снова.
          if (s.sent === id) s.sent = before
        })
    }

    const request = () => {
      if (!attentive()) return
      let max = 0
      for (const id of s.visible) if (id > max) max = id
      if (max > s.want) s.want = max
      if (s.want <= pointer() || s.timer !== undefined) return
      const wait = Math.max(0, MARK_INTERVAL_MS - (Date.now() - s.lastAt))
      s.timer = setTimeout(flush, wait)
    }

    s.observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          const id = Number((entry.target as HTMLElement).getAttribute(READ_ID_ATTR))
          if (!Number.isFinite(id)) continue
          if (shown(entry)) s.visible.add(id)
          else s.visible.delete(id)
        }
        request()
      },
      { root: rootRef.current, threshold: THRESHOLDS },
    )

    // Вернулись на вкладку или в окно — досчитать то, что уже на экране.
    document.addEventListener('visibilitychange', request)
    window.addEventListener('focus', request)
    return () => {
      document.removeEventListener('visibilitychange', request)
      window.removeEventListener('focus', request)
      s.observer?.disconnect()
      s.observer = null
      if (s.timer !== undefined) clearTimeout(s.timer)
      s.timer = undefined
    }
  }, [rootRef, chatId, meId])

  // Набор строк изменился — наблюдать за новыми узлами (уже наблюдаемые не дублируются).
  useEffect(() => {
    const root = rootRef.current
    const observer = state.current.observer
    if (!root || !observer) return
    root.querySelectorAll<HTMLElement>(`[${READ_ID_ATTR}]`).forEach((el) => observer.observe(el))
  }, [rootRef, contentKey, chatId])
}
