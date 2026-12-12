// Движок звонка, адаптер и слой звонка не попадают в основной бандл: от src/main.tsx до них
// нет ни одного статического импорта — только import() в CallShell под VITE_CALLS_ENABLED
// (при `0` Vite вырезает его вместе с чанком; проверяется сборкой). Рингтон
// (features/call-ringtone) — тоже только в чанке: его импортирует лишь CallSurface.
// Экраны звонка (widgets/call, features/call/model) статически тянет гостевая страница
// /g/:token (Ф10), поэтому здесь не проверяются.

import { describe, expect, it } from 'vitest'

/** Исходники всего src: путь от корня проекта (`/src/...`) → текст. */
const SOURCES = import.meta.glob<string>('/src/**/*.{ts,tsx}', {
  query: '?raw',
  import: 'default',
  eager: true,
})

/** Модули звонка, которые должны грузиться только отдельным чанком. */
const CALL_CODE = [
  /^\/src\/rtc\//,
  /^\/src\/features\/call\/engine\//,
  /^\/src\/app\/call\/CallLayer\.tsx$/,
  /^\/src\/app\/call\/CallSurface\.tsx$/,
  // Рингтон входящего вызова (синтез и хук) — только в чанке звонка.
  /^\/src\/features\/call-ringtone\//,
]

function dirOf(path: string): string {
  return path.slice(0, path.lastIndexOf('/'))
}

/** Склеивает путь и убирает `.` / `..`. */
function normalize(path: string): string {
  const out: string[] = []
  for (const part of path.split('/')) {
    if (part === '' || part === '.') continue
    if (part === '..') out.pop()
    else out.push(part)
  }
  return `/${out.join('/')}`
}

function resolveImport(from: string, spec: string): string | null {
  let base: string
  if (spec.startsWith('@/')) base = `/src/${spec.slice(2)}`
  else if (spec.startsWith('.')) base = normalize(`${dirOf(from)}/${spec}`)
  else return null // пакет из node_modules
  for (const candidate of [
    base,
    `${base}.ts`,
    `${base}.tsx`,
    `${base}/index.ts`,
    `${base}/index.tsx`,
  ]) {
    if (candidate in SOURCES) return candidate
  }
  return null // CSS, шрифты и прочее не из кода
}

/** Статические импорты значений (без `import type` / `export type` и без `import()`). */
function staticImports(file: string): string[] {
  const code = SOURCES[file] ?? ''
  const specs: string[] = []
  const fromRe = /(?:^|\n)\s*(import|export)\s+([^'";]*?)\s+from\s+['"]([^'"]+)['"]/g
  for (const m of code.matchAll(fromRe)) {
    if (/^type\s/.test(m[2]!)) continue
    specs.push(m[3]!)
  }
  for (const m of code.matchAll(/(?:^|\n)\s*import\s+['"]([^'"]+)['"]/g)) specs.push(m[1]!)
  return specs
}

function reachableFrom(entry: string): Set<string> {
  const seen = new Set<string>()
  const queue = [entry]
  while (queue.length > 0) {
    const file = queue.pop()!
    if (seen.has(file)) continue
    seen.add(file)
    for (const spec of staticImports(file)) {
      const target = resolveImport(file, spec)
      if (target && !seen.has(target)) queue.push(target)
    }
  }
  return seen
}

describe('чанк звонка', () => {
  it('основной бандл не тянет код звонка статическими импортами', () => {
    const reachable = [...reachableFrom('/src/main.tsx')]
    expect(reachable.length).toBeGreaterThan(50)
    expect(reachable).toContain('/src/app/call/CallShell.tsx')
    const leaked = reachable.filter((f) => CALL_CODE.some((re) => re.test(f)))
    expect(leaked).toEqual([])
  })

  it('рингтон импортирует только CallSurface', () => {
    const importers = Object.keys(SOURCES).filter(
      (file) =>
        !file.startsWith('/src/features/call-ringtone/') &&
        !file.endsWith('.test.ts') &&
        !file.endsWith('.test.tsx') &&
        staticImports(file).some((spec) =>
          resolveImport(file, spec)?.startsWith('/src/features/call-ringtone/'),
        ),
    )
    expect(importers).toEqual(['/src/app/call/CallSurface.tsx'])
  })
})
