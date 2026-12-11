// Подставной WebSocket: подменяет globalThis.WebSocket для `/ws` и `/ws/guest`, слушает
// шину фактов и открывает dev-панель и `window.__ws`. Вызывается из mocks/index.ts только
// в `npm run dev:mock`. Транспорт «подставной/настоящий» — `__ws.transport.set('real')`
// (localStorage, перезагружает страницу).

import { ws } from '../../ws'
import { mountPanel } from './panel'
import { scenarios, wsTransport } from './scenarios'
import { listenBus, server, startCalls } from './server'
import { patchWebSocket } from './socket'

/** Инструменты подставного WebSocket в консоли (только `npm run dev:mock`). */
export interface MockWsTools {
  /** Клиент `@/ws`: `__ws.client.status()`, `__ws.client.request(...)`. */
  client: typeof ws
  /** Текущее состояние соединения. */
  status(): ReturnType<typeof ws.status>
  scenarios: typeof scenarios
  transport: typeof wsTransport
}

declare global {
  interface Window {
    __ws?: MockWsTools
  }
}

export function setup(): void {
  patchWebSocket(server)
  listenBus()
  startCalls()
  mountPanel()
  window.__ws = { client: ws, status: () => ws.status(), scenarios, transport: wsTransport }
  console.info(
    `[mock] WebSocket is ${wsTransport.get() === 'mock' ? 'mocked' : 'real'}; tools: window.__ws (status, scenarios, transport)`,
  )
}
