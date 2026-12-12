// Рингтон входящего личного вызова: играет, пока вызов есть, вкладка ведущая по звуку и
// «Звук» включён. Останавливается, когда вызов снят (принят, отклонён, истёк, отвечен в
// другой вкладке — `incoming` становится `null`; истечение считает контроллер с учётом
// сдвига часов сервера), при размонтировании и при выключении «Звука». Новый `callId` —
// рингтон начинается заново. Если пользователь уже в звонке, вместо цикла звучит один
// короткий сигнал при появлении вызова.

import { useEffect } from 'react'
import { useIsSoundLeader } from '@/features/notification-sound'
import { canPlaySound, useNotificationSettings } from '@/features/notifications'
import { playCallWaitingSignal, startRingtone } from '../lib/ringtone'

/** Что нужно от входящего вызова (IncomingCallView). */
export interface RingingCall {
  callId: string
}

export interface RingtoneOptions {
  /** Пользователь уже в звонке: один короткий сигнал вместо цикла. */
  inCall?: boolean
}

export function useRingtone(incoming: RingingCall | null, options: RingtoneOptions = {}): void {
  const { sound } = useNotificationSettings()
  const leader = useIsSoundLeader()
  const callId = incoming?.callId ?? null
  const inCall = options.inCall ?? false

  useEffect(() => {
    // canPlaySound() — свежее значение: снимок настроек мог устареть, пока на него никто
    // не был подписан (флаг меняли в другой вкладке).
    if (callId === null || !sound || !leader || !canPlaySound()) return
    if (inCall) {
      void playCallWaitingSignal()
      return
    }
    return startRingtone()
  }, [callId, sound, leader, inCall])
}
