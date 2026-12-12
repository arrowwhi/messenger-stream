import { randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import type { ProjectName } from './stand'

/** Ключи тестовых пользователей; на каждом сервере стенда — свой набор. */
export const USER_KEYS = ['anna', 'boris', 'vera'] as const
export type UserKey = (typeof USER_KEYS)[number]

const NAMES: Record<UserKey, string> = {
  anna: 'Анна Тестова',
  boris: 'Борис Тестов',
  vera: 'Вера Тестова',
}

export interface TestUser {
  key: UserKey
  login: string
  name: string
  /** Только в памяти и во временном файле прогона (0600, вне репозитория). */
  password: string
}

export interface RunData {
  suffix: string
  users: Record<ProjectName, Record<UserKey, TestUser>>
}

/** Пароль генерируется на каждый прогон и нигде не печатается. */
export function newPassword(): string {
  return randomBytes(18).toString('base64url')
}

export function makeUsers(suffix: string): Record<UserKey, TestUser> {
  const out = {} as Record<UserKey, TestUser>
  for (const key of USER_KEYS) {
    out[key] = { key, login: `${key}_${suffix}`, name: NAMES[key], password: newPassword() }
  }
  return out
}

/** Папка прогона (создаёт globalSetup, удаляет globalTeardown). */
export function runDir(): string {
  const dir = process.env.E2E_RUN_DIR
  if (!dir) throw new Error('E2E_RUN_DIR is not set: tests must run through playwright globalSetup')
  return dir
}

export function storageStatePath(project: ProjectName, key: UserKey): string {
  return join(runDir(), `state-${project}-${key}.json`)
}

let cached: RunData | null = null
export function runData(): RunData {
  cached ??= JSON.parse(readFileSync(join(runDir(), 'users.json'), 'utf8')) as RunData
  return cached
}
