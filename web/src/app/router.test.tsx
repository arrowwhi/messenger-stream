// @vitest-environment jsdom
import { matchRoutes } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'

// Флаг звонков задаётся при сборке; маршруты строятся при загрузке модуля, поэтому
// модуль маршрутов загружается заново для каждого значения флага.
const flags = vi.hoisted(() => ({ calls: false }))
vi.mock('@/shared/config/features', () => ({
  get CALLS_ENABLED() {
    return flags.calls
  },
}))

async function deepestPath(url: string): Promise<string | undefined> {
  vi.resetModules()
  const { router } = await import('./router')
  const matches = matchRoutes(router.routes, url) ?? []
  return matches.at(-1)?.route.path
}

// Загрузка всего дерева маршрутов (все страницы) под нагрузкой бывает дольше 5 с.
describe('маршрут гостевой ссылки /g/:token', { timeout: 60_000 }, () => {
  afterEach(() => {
    flags.calls = false
  })

  it('звонки выключены (как в web/.env) — «Страница не найдена»', async () => {
    flags.calls = false
    expect(await deepestPath('/g/demo')).toBe('*')
  })

  it('звонки включены — страница гостя', async () => {
    flags.calls = true
    expect(await deepestPath('/g/demo')).toBe('/g/:token')
  })
})
