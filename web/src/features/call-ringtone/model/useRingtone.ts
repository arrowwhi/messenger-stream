// Рингтон входящего личного вызова: играет, пока вызов есть, вкладка ведущая по звуку и
// «Звук» включён. Останавливается, когда вызов снят (принят, отклонён, истёк, отвечен в
// другой вкладке — `incoming` становится `null`), по `expiresAt` на всякий случай, при
// размонтировании и при выключении «Звука». Новый `callId` — рингтон начинается заново.

import { useEffect } from 'react'
import { useIsSoundLeader } from '@/features/notification-sound'
import { canPlaySound, useNotificationSettings } from '@/features/notifications'
import { startRingtone } from '../lib/ringtone'

/** Что нужно от входящего вызова (IncomingCallView). */
export interface RingingCall {
  callId: string
  expiresAt: string
}

export function useRingtone(incoming: RingingCall | null): void {
  const { sound } = useNotificationSettings()
  const leader = useIsSoundLeader()
  const callId = incoming?.callId ?? null
  const expiresAt = incoming?.expiresAt ?? null

  useEffect(() => {
    // canPlaySound() — свежее значение: снимок настроек мог устареть, пока на него никто
    // не был подписан (флаг меняли в другой вкладке).
    if (callId === null || expiresAt === null || !sound || !leader || !canPlaySound()) return
    const left = Date.parse(expiresAt) - Date.now()
    if (!(left > 0)) return
    const stop = startRingtone()
    const timer = setTimeout(stop, left)
    return () => {
      clearTimeout(timer)
      stop()
    }
  }, [callId, expiresAt, sound, leader])
}
