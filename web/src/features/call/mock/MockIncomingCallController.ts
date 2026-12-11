import type { IncomingCallController, IncomingCallView } from '../model/types'

/** Подставной входящий вызов (D2): «Принять» и «Отклонить» просто убирают карточку. */
export class MockIncomingCallController implements IncomingCallController {
  private view: IncomingCallView | null
  private readonly listeners = new Set<() => void>()

  constructor(
    view: IncomingCallView | null,
    private readonly onResolve?: (result: 'accepted' | 'declined', callId: string) => void,
  ) {
    this.view = view
  }

  getSnapshot = (): IncomingCallView | null => this.view

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  accept = (callId: string): void => this.resolve('accepted', callId)

  decline = (callId: string): void => this.resolve('declined', callId)

  private resolve(result: 'accepted' | 'declined', callId: string): void {
    if (this.view?.callId !== callId) return
    this.view = null
    this.listeners.forEach((listener) => listener())
    this.onResolve?.(result, callId)
  }
}
