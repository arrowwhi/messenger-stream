import { defineConfig, mergeConfig } from 'vitest/config'
import viteConfig from './vite.config.ts'

// Единая настройка тестов (npm test): та же сборка, что у Vite (алиас @/, CSS Modules).
// Окружение по умолчанию — node (клиент WebSocket и чистые функции); тесты компонентов
// включают jsdom у себя строкой `// @vitest-environment jsdom`.
export default defineConfig((env) =>
  mergeConfig(viteConfig(env), {
    test: {
      environment: 'node',
      include: ['src/**/*.test.{ts,tsx}'],
      setupFiles: ['./src/test/setup.ts'],
      css: { modules: { classNameStrategy: 'non-scoped' } },
    },
  }),
)
