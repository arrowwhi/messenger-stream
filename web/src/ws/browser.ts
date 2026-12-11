// Зависимости клиента от браузера: настоящий WebSocket на том же origin, события сети
// и видимости вкладки. WebSocket берётся из globalThis в момент подключения — так
// подставной сервер (`mocks/ws`, только `npm run dev:mock`) может подменить его, а
// клиент про моки ничего не знает.

import type { SocketLike, WsDeps, WsEnvironment, WsPath } from './client'

function socketUrl(path: WsPath): string {
  const { protocol, host } = window.location
  return `${protocol === 'https:' ? 'wss' : 'ws'}://${host}${path}`
}

const browserEnvironment: WsEnvironment = {
  isOnline() {
    return typeof navigator === 'undefined' || navigator.onLine !== false
  },
  watch({ online, offline, visible }) {
    if (typeof window === 'undefined') return () => {}
    const onVisibility = () => {
      if (document.visibilityState === 'visible') visible()
    }
    window.addEventListener('online', online)
    window.addEventListener('offline', offline)
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      window.removeEventListener('online', online)
      window.removeEventListener('offline', offline)
      document.removeEventListener('visibilitychange', onVisibility)
    }
  },
}

export function browserDeps(): WsDeps {
  return {
    createSocket: (path): SocketLike => new globalThis.WebSocket(socketUrl(path)),
    env: browserEnvironment,
    random: Math.random,
    warn: import.meta.env.DEV ? (message, detail) => console.warn(message, detail) : () => {},
  }
}
