// Подставной REST: подменяет транспорт клиента API и открывает инструменты в консоли
// (`window.__stream`). Вызывается из mocks/index.ts только в `npm run dev:mock`.

import { api } from '../../api'
import { setTransport } from '../../api/http'
import { useSessionStore } from '../../entities/session'
import { bus } from '../bus'
import { mock, storedScenario } from '../controls'
import { db } from '../db'
import { mockFetch } from './transport'

/** Инструменты разработчика в консоли браузера (только `npm run dev:mock`). */
export interface StreamDevTools {
  api: typeof api
  session: typeof useSessionStore
  mock: typeof mock
  db: typeof db
  bus: typeof bus
}

declare global {
  interface Window {
    __stream?: StreamDevTools
  }
}

export function setup(): void {
  // mocks/index.ts уже залил сценарий `default`; сохранённый другой — применяем.
  const scenario = storedScenario()
  if (scenario !== 'default') db.reset(scenario)

  setTransport(mockFetch)
  window.__stream = { api, session: useSessionStore, mock, db, bus }
  console.info('[mock] REST is mocked; tools: window.__stream (api, session, mock, db, bus)')
}
