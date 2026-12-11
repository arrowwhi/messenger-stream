// Переключатели подставного сервера: задержка, сценарий данных, «нет сети» и
// принудительные ошибки. Хранятся в localStorage и переживают перезагрузку.
// Из консоли: `__stream.mock.set({ delay: [300, 1200] })`, `__stream.mock.reset()`.

import type { Op, S } from '../api/contract'
import { db } from './db'
import type { Scenario } from './db'

type ErrorCode = S['ErrorCode']

export interface FailRule {
  /** Какая операция падает; `'*'` — любая. */
  op: Op | '*'
  code: ErrorCode
  /** HTTP-статус; по умолчанию выводится из кода. */
  status?: number
  /** Сколько раз сработать, потом правило снимается; без поля — пока не снимут. */
  times?: number
}

export interface Controls {
  /** Задержка ответа, мс: число или диапазон [min, max]. */
  delay: number | [min: number, max: number]
  /** Набор данных; смена сценария перезаливает данные (`db.reset`). */
  scenario: Scenario
  /** Любой запрос падает как сетевая ошибка (TypeError, как у fetch). */
  offline: boolean
  /** Принудительные ошибки; проверяются по порядку, срабатывает первое подходящее правило. */
  fail: FailRule[]
}

const STORAGE_KEY = 'stream.mock.controls'

const DEFAULTS: Controls = { delay: 150, scenario: 'default', offline: false, fail: [] }

/** Статус по коду ошибки — как в таблице `ErrorCode` контракта. */
export const STATUS_BY_CODE: Record<ErrorCode, number> = {
  bad_request: 400,
  unauthorized: 401,
  invalid_credentials: 401,
  forbidden: 403,
  origin_invalid: 403,
  not_in_call: 403,
  not_found: 404,
  invite_invalid: 404,
  guest_link_invalid: 404,
  login_taken: 409,
  invite_used: 409,
  invite_limit: 409,
  owner_must_transfer: 409,
  room_full: 409,
  idempotency_conflict: 409,
  validation_failed: 422,
  group_only: 422,
  message_is_system: 422,
  rate_limited: 429,
  internal: 500,
}

function read(): Controls {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return structuredClone(DEFAULTS)
    return { ...structuredClone(DEFAULTS), ...(JSON.parse(raw) as Partial<Controls>) }
  } catch {
    return structuredClone(DEFAULTS)
  }
}

function write(c: Controls): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(c))
  } catch {
    // localStorage недоступен — переключатели живут до перезагрузки.
  }
}

let controls = read()

const resetListeners = new Set<() => void>()

/** Подписка на сброс переключателей (`mock.reset()`) и смену сценария. */
export function onControlsReset(fn: () => void): () => void {
  resetListeners.add(fn)
  return () => {
    resetListeners.delete(fn)
  }
}

function notifyReset(): void {
  for (const fn of [...resetListeners]) fn()
}

export const mock = {
  get(): Controls {
    return structuredClone(controls)
  },

  /** Меняет переключатели; смена `scenario` сразу перезаливает данные. */
  set(patch: Partial<Controls>): void {
    const scenarioChanged = patch.scenario !== undefined && patch.scenario !== controls.scenario
    controls = { ...controls, ...structuredClone(patch) }
    write(controls)
    if (scenarioChanged) {
      db.reset(controls.scenario)
      notifyReset()
    }
  },

  /** Переключатели по умолчанию (и данные сценария `default`, если сценарий был другой). */
  reset(): void {
    const scenarioChanged = controls.scenario !== DEFAULTS.scenario
    controls = structuredClone(DEFAULTS)
    write(controls)
    if (scenarioChanged) db.reset(controls.scenario)
    notifyReset()
  },
}

/** Задержка очередного ответа, мс. */
export function nextDelay(): number {
  const d = controls.delay
  if (typeof d === 'number') return Math.max(0, d)
  const [min, max] = d
  return Math.max(0, min + Math.random() * (max - min))
}

export function isOffline(): boolean {
  return controls.offline
}

/** Первое подходящее правило ошибки для операции; учитывает и уменьшает `times`. */
export function takeFailure(op: Op): { code: ErrorCode; status: number } | undefined {
  const index = controls.fail.findIndex((r) => r.op === '*' || r.op === op)
  const rule = controls.fail[index]
  if (!rule) return undefined
  if (rule.times !== undefined) {
    const left = rule.times - 1
    controls.fail =
      left > 0
        ? controls.fail.map((r, i) => (i === index ? { ...r, times: left } : r))
        : controls.fail.filter((_, i) => i !== index)
    write(controls)
  }
  return { code: rule.code, status: rule.status ?? STATUS_BY_CODE[rule.code] }
}

/** Сценарий из сохранённых переключателей — применяется при старте подставного режима. */
export function storedScenario(): Scenario {
  return controls.scenario
}
