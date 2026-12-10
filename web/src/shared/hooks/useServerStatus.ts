import { useEffect, useState } from 'react'
import { fetchReadiness } from '../../api/http'

export type ServerStatus = 'checking' | 'online' | 'offline'

const POLL_INTERVAL_MS = 15_000

/** Периодически спрашивает /ready и сообщает, доступен ли сервер. */
export function useServerStatus(): ServerStatus {
  const [status, setStatus] = useState<ServerStatus>('checking')

  useEffect(() => {
    let controller: AbortController | null = null

    const check = async () => {
      controller?.abort()
      controller = new AbortController()
      try {
        const readiness = await fetchReadiness(controller.signal)
        setStatus(readiness.status === 'fail' ? 'offline' : 'online')
      } catch (error) {
        if (error instanceof DOMException && error.name === 'AbortError') return
        setStatus('offline')
      }
    }

    void check()
    const timer = window.setInterval(() => void check(), POLL_INTERVAL_MS)

    return () => {
      window.clearInterval(timer)
      controller?.abort()
    }
  }, [])

  return status
}
