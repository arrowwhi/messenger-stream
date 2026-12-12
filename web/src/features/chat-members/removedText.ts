import type { S } from '@/api'

/** Тост после удаления группы своим выходом (владелец был единственным участником). */
export const GROUP_DELETED_TEXT = 'Группа удалена'

/**
 * Текст тоста, когда пришёл `chat.removed`, а сам пользователь в этой вкладке не выходил.
 * Если по последним известным данным он был владельцем и единственным участником —
 * группу удалил его выход в другой вкладке; иначе его удалили из группы.
 * `members` — загруженный список участников (точнее `member_count`), если он есть.
 */
export function chatRemovedText(
  chat: S['Chat'] | undefined,
  members: S['Member'][] | undefined,
  meId: number | undefined,
): string {
  if (chat?.type === 'group' && meId !== undefined && chat.owner_id === meId) {
    const count = members?.length ?? chat.member_count
    if (count === 1) return GROUP_DELETED_TEXT
  }
  return 'Вас удалили из группы'
}
