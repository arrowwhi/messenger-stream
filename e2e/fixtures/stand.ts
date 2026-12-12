import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

/** Корень e2e/ и репозитория. */
export const E2E_DIR = resolve(dirname(fileURLToPath(import.meta.url)), '..')
export const ROOT = resolve(E2E_DIR, '..')

/** Папка состояния стенда — та же, что в scripts/stand.sh. */
export function standStateDir(): string {
  const base = process.env.E2E_STATE_DIR ?? join(process.env.TMPDIR ?? tmpdir(), 'stream-e2e')
  return base.replace(/\/+$/, '')
}

export type ProjectName = 'chats' | 'calls'
export const PROJECTS: ProjectName[] = ['chats', 'calls']

export interface StandEnv {
  urls: Record<ProjectName, string>
  dsns: Record<ProjectName, string>
}

/** Прочитать stand.env, который пишет `stand.sh up`. */
export function readStandEnv(): StandEnv {
  const file = join(standStateDir(), 'stand.env')
  const vars = new Map<string, string>()
  for (const line of readFileSync(file, 'utf8').split('\n')) {
    const i = line.indexOf('=')
    if (i > 0) vars.set(line.slice(0, i), line.slice(i + 1))
  }
  const get = (k: string) => {
    const v = vars.get(k)
    if (!v) throw new Error(`stand.env: no ${k}`)
    return v
  }
  return {
    urls: { chats: get('E2E_CHATS_URL'), calls: get('E2E_CALLS_URL') },
    dsns: { chats: get('E2E_CHATS_DSN'), calls: get('E2E_CALLS_DSN') },
  }
}

/** Запустить scripts/stand.sh с командой (вывод — в консоль прогона). */
export function stand(command: 'up' | 'down'): void {
  execFileSync('bash', [join(E2E_DIR, 'scripts', 'stand.sh'), command], {
    stdio: ['ignore', 'inherit', 'inherit'],
  })
}

/** Стенд поднят снаружи (`make e2e-stand`), globalSetup/Teardown его не трогают. */
export const reuseStand = () => process.env.E2E_REUSE_STAND === '1'
