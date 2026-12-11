// Точка входа подставного режима (`npm run dev:mock`). Загружается из main.tsx только
// в разработке с VITE_MOCK=1, в сборку не попадает.
//
// Каждая часть подставного сервера живёт в своей папке и экспортирует
// `setup(): void | Promise<void>` из `mocks/<часть>/setup.ts`. Части запускаются
// последовательно, в алфавитном порядке пути (`rest` раньше `ws`), после сброса данных.

import { db } from './db'

interface SetupModule {
  setup(): void | Promise<void>
}

const parts = import.meta.glob<SetupModule>('./*/setup.ts')

db.reset()
// Метка подставного режима: по ней проверяется, что этот код не попал в прод-бандл.
;(globalThis as { __STREAM_MOCK__?: boolean }).__STREAM_MOCK__ = true
console.info('[mock] mock mode is on (npm run dev:mock), data from src/mocks')

for (const path of Object.keys(parts).sort()) {
  const load = parts[path]!
  const part = await load()
  await part.setup()
}
