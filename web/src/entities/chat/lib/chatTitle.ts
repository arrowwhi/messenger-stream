import type { S } from '@/api'
import { userColorKey } from '@/entities/user'

/** Название чата: у группы — `title`, у личного — имя собеседника. */
export function chatTitle(chat: Pick<S['Chat'], 'title' | 'peer'>): string {
  return chat.title ?? chat.peer?.name ?? 'Чат'
}

/** Ключ цвета аватара: у личного чата — цвет собеседника, у группы — свой. */
export function chatColorKey(chat: Pick<S['Chat'], 'id' | 'type' | 'peer'>): string {
  return chat.type === 'direct' && chat.peer ? userColorKey(chat.peer.id) : `g${chat.id}`
}
