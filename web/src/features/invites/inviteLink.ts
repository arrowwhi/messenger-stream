/** Ссылка регистрации по инвайту: `<origin>/register/<code>` (маршрут /register/:invite). */
export function inviteLink(code: string): string {
  return `${window.location.origin}/register/${encodeURIComponent(code)}`
}

/** Скопировать текст в буфер; false — нет доступа (не HTTPS, запрет браузера). */
export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (!navigator.clipboard) return false
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}
