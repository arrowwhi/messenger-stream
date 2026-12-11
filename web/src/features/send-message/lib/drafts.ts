// Черновики поля ввода: по ключу `stream.draft.<userId>.<chatId>` в localStorage.
// Пишутся с задержкой (см. Composer), стираются при отправке и при выходе из сессии.

const PREFIX = 'stream.draft.'

function key(userId: number, chatId: number): string {
  return `${PREFIX}${userId}.${chatId}`
}

/** localStorage может быть недоступен (приватный режим, запрет cookie) — тогда без черновиков. */
function storage(): Storage | null {
  try {
    return window.localStorage
  } catch {
    return null
  }
}

export function readDraft(userId: number, chatId: number): string {
  try {
    return storage()?.getItem(key(userId, chatId)) ?? ''
  } catch {
    return ''
  }
}

/** Пустой текст удаляет черновик. */
export function writeDraft(userId: number, chatId: number, text: string): void {
  try {
    const s = storage()
    if (!s) return
    if (text.trim() === '') s.removeItem(key(userId, chatId))
    else s.setItem(key(userId, chatId), text)
  } catch {
    // Переполнение или запрет записи — черновик просто не сохранится.
  }
}

export function clearDraft(userId: number, chatId: number): void {
  writeDraft(userId, chatId, '')
}

/**
 * Стереть все черновики (выход из сессии). При закрытии сессии пользователь уже
 * сброшен, поэтому стираются черновики всех пользователей этого браузера.
 */
export function clearAllDrafts(): void {
  try {
    const s = storage()
    if (!s) return
    const keys: string[] = []
    for (let i = 0; i < s.length; i++) {
      const k = s.key(i)
      if (k?.startsWith(PREFIX)) keys.push(k)
    }
    keys.forEach((k) => s.removeItem(k))
  } catch {
    // См. writeDraft.
  }
}
