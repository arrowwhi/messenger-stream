import { useEffect, useState, useSyncExternalStore } from 'react'
import { api } from '@/api'
import { ws } from '@/ws'
import { createGuestCallController } from '../controller'
import { GuestFlow, type GuestFlowDeps } from './guestFlow'
import { createGuestSessionStorage } from './storage'
import type { GuestFlowState } from './types'

/** Настоящие зависимости модели: REST, `@/ws`, sessionStorage, контроллер звонка гостя. */
export function defaultGuestFlowDeps(): GuestFlowDeps {
  return {
    preview: (token, signal) => api.guest.preview(token, { signal }),
    createSession: (token, name, signal) => api.guest.createSession(token, { name }, { signal }),
    ws: {
      connectGuest: (token) => ws.connectGuest(token),
      disconnect: () => ws.disconnect(),
      status: () => ws.status(),
      subscribeStatus: (handler) => ws.subscribeStatus(handler),
      onCallEnded: (handler) => ws.on('call.ended', handler),
      onPeerLeft: (handler) => ws.on('call.peer.left', handler),
    },
    storage: createGuestSessionStorage(),
    createController: createGuestCallController,
  }
}

/**
 * Модель гостя для ссылки `linkToken` на время жизни компонента: запускается при
 * монтировании, останавливается при размонтировании (соединение закрывается, токен во
 * вкладке остаётся — перезагрузка вернёт в звонок). Смена ссылки — новый `key` у компонента.
 */
export function useGuestFlow(
  linkToken: string,
  deps?: () => GuestFlowDeps,
): { flow: GuestFlow; state: GuestFlowState } {
  const [flow] = useState(() => new GuestFlow(linkToken, (deps ?? defaultGuestFlowDeps)()))
  useEffect(() => {
    flow.start()
    return () => flow.stop()
  }, [flow])
  const state = useSyncExternalStore(flow.subscribe, flow.getState)
  return { flow, state }
}
