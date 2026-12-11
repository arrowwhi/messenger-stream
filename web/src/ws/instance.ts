// Единственный экземпляр клиента на вкладку. Хранится в globalThis, поэтому HMR модулей
// `@/ws` не создаёт второе соединение: перезагруженный модуль берёт тот же клиент.

import { browserDeps } from './browser'
import { WsClient } from './client'

const KEY = '__streamWsClient__'

type WithClient = typeof globalThis & { [KEY]?: WsClient }

const g = globalThis as WithClient

export const client: WsClient = (g[KEY] ??= new WsClient(browserDeps()))
