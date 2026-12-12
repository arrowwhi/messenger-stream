// Уведомления браузера о новых сообщениях: подписка на `message.new` на уровне
// приложения (не только открытого чата). Подключается один раз — элементом маршрута
// `MessageNotifications` под `RequireAuth` (только при входе).
//
// Звук здесь же, но отдельно от уведомления: сигнал играет features/notification-sound
// (`useMessageSound` — своё правило, разблокировка автовоспроизведения, одна вкладка из
// нескольких). Само уведомление браузера всегда `silent: true`, чтобы звук не двоился.
// Текст сообщений в консоль не пишется.

import { useLayoutEffect, useRef } from 'react'
import { useNavigate } from 'react-router'
import type { S } from '@/api'
import { chatTitle, getChat } from '@/entities/chat'
import { useSessionStore } from '@/entities/session'
import { ensureUsers, getUser } from '@/entities/user'
import { useMessageSound } from '@/features/notification-sound'
import { canNotify } from '@/features/notifications'
import { useRealtimeEvent } from '@/shared/realtime'
import { notificationContent, notificationTag, shouldNotify } from '../lib/notificationContent'

/** Имя автора, пока профиль не загружен. */
const UNKNOWN_AUTHOR = 'Участник'

function pageInactive(): boolean {
  return document.hidden || !document.hasFocus()
}

function show(message: S['Message'], onOpen: (chatId: number) => void): void {
  const chat = getChat(message.chat_id)
  const author = getUser(message.author_id)?.name ?? chat?.peer?.name
  if (!author) ensureUsers([message.author_id])
  const { title, body } = notificationContent({
    chatType: chat?.type ?? 'group',
    chatTitle: chat ? chatTitle(chat) : 'Новое сообщение',
    authorName: author ?? UNKNOWN_AUTHOR,
    text: message.text ?? '',
  })
  try {
    const notification = new Notification(title, {
      body,
      tag: notificationTag(message.chat_id),
      silent: true,
    })
    notification.onclick = () => {
      window.focus()
      onOpen(message.chat_id)
      notification.close()
    }
  } catch {
    // Браузер не даёт создать уведомление из страницы (Chrome на Android требует
    // Service Worker) — молча пропускаем.
  }
}

/** Подписка на новые сообщения для уведомлений браузера. */
export function useMessageNotifications(): void {
  const navigate = useNavigate()
  const navigateRef = useRef(navigate)
  useLayoutEffect(() => {
    navigateRef.current = navigate
  })
  const playSound = useMessageSound()

  useRealtimeEvent('message.new', ({ message }) => {
    const meId = useSessionStore.getState().user?.id ?? null
    const notify = shouldNotify({
      authorId: message.author_id,
      meId,
      kind: message.kind,
      pageInactive: pageInactive(),
      allowed: canNotify(),
    })
    if (notify) show(message, (chatId) => void navigateRef.current(`/chats/${chatId}`))
    playSound(message, meId)
  })
}

/**
 * Подписка на уведомления как элемент маршрута: рендерится только под `RequireAuth`,
 * поэтому страницы витрины (`/__ui`) с каркасом не подписываются.
 */
export function MessageNotifications(): null {
  useMessageNotifications()
  return null
}
