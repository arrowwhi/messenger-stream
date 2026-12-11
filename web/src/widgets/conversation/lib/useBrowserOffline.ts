import { useSyncExternalStore } from 'react'

function subscribe(onChange: () => void): () => void {
  window.addEventListener('online', onChange)
  window.addEventListener('offline', onChange)
  return () => {
    window.removeEventListener('online', onChange)
    window.removeEventListener('offline', onChange)
  }
}

const isOffline = () => navigator.onLine === false

/**
 * Браузер сообщает, что сети нет. Нужен баннеру отдельно от статуса realtime: пока источник
 * WebSocket не подключён, `realtime.status()` остаётся `connecting` и офлайн не отражает.
 */
export function useBrowserOffline(): boolean {
  return useSyncExternalStore(subscribe, isOffline, () => false)
}
