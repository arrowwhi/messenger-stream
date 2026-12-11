// Переменные окружения подставного режима. Файл без import/export — глобальное объявление,
// которое сливается с ImportMetaEnv из vite/client (и из src/vite-env.d.ts, если он есть).

interface ImportMetaEnv {
  /** `1` — включить подставной сервер (web/.env.mock, `npm run dev:mock`). */
  readonly VITE_MOCK?: string
}
