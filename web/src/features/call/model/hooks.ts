import {
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useSyncExternalStore,
} from 'react'
import { CallControllerContext, IncomingCallContext } from './context'
import type {
  CallActions,
  CallController,
  CallEvent,
  CallSnapshot,
  IncomingCallController,
  IncomingCallView,
} from './types'

export function useCallController(): CallController {
  const controller = useContext(CallControllerContext)
  if (!controller) throw new Error('useCallController: нет CallProvider выше по дереву')
  return controller
}

/**
 * Часть снимка звонка; компонент перерисовывается, только когда результат изменился (===).
 * Селектор должен возвращать примитив или часть снимка (стабильную ссылку), а не новый
 * объект: как у zustand. Нужен производный объект — возьмите части и считайте в рендере.
 */
export function useCallSnapshot<T>(selector: (snapshot: CallSnapshot) => T): T {
  const controller = useCallController()
  // Методы зовём через контроллер: адаптер не обязан привязывать их к себе
  const subscribe = useCallback(
    (listener: () => void) => controller.subscribe(listener),
    [controller],
  )
  return useSyncExternalStore(subscribe, () => selector(controller.getSnapshot()))
}

export function useCallActions(): CallActions {
  return useCallController().actions
}

/** Подписка на разовые события звонка (тосты). Слушатель может меняться между рендерами. */
export function useCallEvents(listener: (event: CallEvent) => void): void {
  const controller = useCallController()
  const listenerRef = useRef(listener)
  useLayoutEffect(() => {
    listenerRef.current = listener
  })
  useEffect(() => controller.onEvent((event) => listenerRef.current(event)), [controller])
}

const subscribeNothing = () => () => undefined
const nothing = () => null

/** Текущий входящий вызов (D2) или null. Без контроллера входящих — всегда null. */
export function useIncomingCall(): IncomingCallView | null {
  const incoming = useContext(IncomingCallContext)
  const subscribe = useCallback(
    (listener: () => void) => incoming?.subscribe(listener) ?? subscribeNothing(),
    [incoming],
  )
  return useSyncExternalStore(subscribe, () => incoming?.getSnapshot() ?? nothing())
}

/** Действия над входящим вызовом; null — контроллера входящих нет. */
export function useIncomingCallActions(): Pick<
  IncomingCallController,
  'accept' | 'decline'
> | null {
  return useContext(IncomingCallContext)
}
