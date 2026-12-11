import { useEffect } from 'react'
import { useRealtimeReady, useRealtimeStatus } from '@/shared/realtime'
import { resumeAll } from './sendQueue'

/**
 * Досылает очередь, когда связь появилась: после каждого `ready` и при переходе
 * статуса в `online`. Подключается экраном переписки.
 */
export function useResumeSending(meId: number | null): void {
  const status = useRealtimeStatus()

  useRealtimeReady(() => {
    if (meId !== null) resumeAll(meId)
  })

  useEffect(() => {
    if (status === 'online' && meId !== null) resumeAll(meId)
  }, [status, meId])
}
