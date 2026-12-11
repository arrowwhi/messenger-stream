/** Куда вести после входа, если `next` нет или он небезопасен. */
export const DEFAULT_AFTER_LOGIN = '/chats'

/**
 * `next` из адреса входа, если это безопасный внутренний путь: начинается с одного `/`
 * (не `//` и не `/\` — это переход на чужой сайт) и не ведёт обратно на вход или
 * регистрацию. Иначе — null.
 */
export function safeNext(next: string | null): string | null {
  if (!next || !next.startsWith('/') || next.startsWith('//') || next.startsWith('/\\')) {
    return null
  }
  let url: URL
  try {
    url = new URL(next, window.location.origin)
  } catch {
    return null
  }
  if (url.origin !== window.location.origin) return null
  const path = url.pathname
  // Разбор схлопывает точки: `/..//evil.com` → путь `//evil.com`, что для браузера
  // снова ссылка на чужой сайт. Проверяем и итоговый путь.
  if (path.startsWith('//') || path.startsWith('/\\')) return null
  if (path === '/login' || path.startsWith('/login/')) return null
  if (path === '/register' || path.startsWith('/register/')) return null
  return `${url.pathname}${url.search}${url.hash}`
}
