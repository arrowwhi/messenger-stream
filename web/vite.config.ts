import { fileURLToPath } from 'node:url'
import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'
import { DEFAULT_APP_NAME } from './src/shared/config/defaultAppName.ts'

// Go-сервис в разработке слушает :8080 (make run / make dev).
const backend = 'http://localhost:8080'
const configDir = fileURLToPath(new URL('.', import.meta.url))

export default defineConfig(({ mode }) => {
  // Без web/.env в <title> осталась бы строка %VITE_APP_NAME%: подставляем значение
  // по умолчанию. Переменные окружения процесса Vite читает раньше файлов .env.
  // .env ищем рядом с этим конфигом (web/), а не в текущем каталоге процесса.
  const env = loadEnv(mode, configDir, 'VITE_')
  process.env.VITE_APP_NAME ||= env.VITE_APP_NAME || DEFAULT_APP_NAME

  return {
    plugins: [react()],
    resolve: {
      // `@/` — корень src: import { Button } from '@/shared/ui'. Повторено в tsconfig.app.json.
      alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
    },
    build: {
      outDir: 'dist',
      emptyOutDir: true,
    },
    server: {
      // Фронтенд ходит в API по относительным адресам — и в разработке, и в проде,
      // поэтому CORS не нужен: в разработке запросы проксирует Vite, в проде
      // фронтенд отдаёт сам Go-сервис.
      //
      // Только объектная форма: короткая запись `'/api': backend` включает в Vite
      // changeOrigin и подменяет Host на адрес бэкенда. Без PUBLIC_URL бэкенд сверяет
      // Origin (http://localhost:5173) с Host, и вход падал бы с 403 origin_invalid.
      proxy: {
        '/api': { target: backend },
        '/ws': { target: backend, ws: true },
        '/healthz': { target: backend },
        '/ready': { target: backend },
      },
    },
  }
})
