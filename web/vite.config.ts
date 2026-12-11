import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Go-сервис в разработке слушает :8080 (make run / make dev).
const backend = 'http://localhost:8080'

export default defineConfig({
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
    proxy: {
      '/api': backend,
      '/ws': { target: backend, ws: true },
      '/healthz': backend,
      '/ready': backend,
    },
  },
})
