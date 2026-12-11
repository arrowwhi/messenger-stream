import type { ReactNode } from 'react'
import { CallControllerContext, IncomingCallContext } from './context'
import type { CallController, IncomingCallController } from './types'

export interface CallProviderProps {
  /** Источник состояния звонка: адаптер движка (Ф11) или подставной контроллер витрины. */
  controller: CallController
  /** Входящие вызовы (D2); без него карточка вызова не показывается. */
  incoming?: IncomingCallController | null
  children: ReactNode
}

/** Подставляет контроллер звонка экранам: они читают только его, не движок. */
export function CallProvider({ controller, incoming = null, children }: CallProviderProps) {
  return (
    <CallControllerContext.Provider value={controller}>
      <IncomingCallContext.Provider value={incoming}>{children}</IncomingCallContext.Provider>
    </CallControllerContext.Provider>
  )
}
