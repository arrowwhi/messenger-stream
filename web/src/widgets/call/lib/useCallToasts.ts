import { useEffect, useRef } from 'react'
import {
  firstName,
  useCallEvents,
  useCallSnapshot,
  useCallUi,
  type CallEvent,
} from '@/features/call/model'
import { toast } from '@/shared/ui'
import { endText } from '../CallEnded'

/**
 * Тосты звонка: разовые события (E3, E9, F1) и итог (E10 «Вы вышли из звонка»,
 * «Звонок завершён», «Звонок продолжается на другом устройстве»). Ставится через
 * CallHost — один раз на всё время звонка, а не на страницу, которая перемонтируется.
 */
export function useCallToasts(): void {
  const setDeviceMenuOpen = useCallUi((s) => s.setDeviceMenuOpen)
  const setCollapsed = useCallUi((s) => s.setCollapsed)

  useCallEvents((event: CallEvent) => {
    const name = event.peerName ? firstName(event.peerName) : null
    switch (event.type) {
      case 'peer_lost':
        toast.show({ text: name ? `${name} отключился` : 'Участник отключился' })
        break
      case 'peer_left':
        toast.show({ text: name ? `${name} покинул звонок` : 'Участник покинул звонок' })
        break
      case 'mic_device_lost':
        toast.show({
          tone: 'error',
          text: 'Микрофон отключён. Выберите другое устройство',
          action: {
            label: 'Выбрать',
            // Меню устройств — в панели управления развёрнутого звонка
            onClick: () => {
              setCollapsed(false)
              setDeviceMenuOpen(true)
            },
          },
        })
        break
      case 'screen_busy':
        toast.show({
          text: name ? `Экран уже показывает ${name}` : 'Экран уже кто-то показывает',
        })
        break
      case 'guest_link_revoked':
        toast.show({ tone: 'success', text: 'Ссылка отозвана' })
        break
      case 'error':
        toast.show({ tone: 'error', text: event.message ?? 'Что-то пошло не так' })
        break
      case 'peer_joined':
        break
    }
  })

  // Итог звонка — тостом в момент перехода в ended (room_full — отдельное окно E7)
  const phase = useCallSnapshot((s) => s.phase)
  const endReason = useCallSnapshot((s) => s.endReason)
  const isGuest = useCallSnapshot((s) => s.self.isGuest)
  const previous = useRef(phase)
  useEffect(() => {
    const was = previous.current
    previous.current = phase
    if (phase !== 'ended' || was === 'ended' || endReason === 'room_full' || isGuest) return
    toast.show({ text: endText(endReason, false).title })
  }, [phase, endReason, isGuest])
}
