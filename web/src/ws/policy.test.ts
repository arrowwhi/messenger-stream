import { describe, expect, it } from 'vitest'
import {
  RATE_LIMITED_MIN_DELAY_MS,
  RECONNECT_BASE_MS,
  RECONNECT_CAP_MS,
  closeAction,
  reconnectDelay,
} from './policy'

describe('reconnectDelay', () => {
  it('растёт экспонентой: верхняя половина интервала 1, 2, 4, 8 с', () => {
    expect(reconnectDelay(1, 0)).toBe(RECONNECT_BASE_MS / 2)
    expect(reconnectDelay(1, 0.999999)).toBe(RECONNECT_BASE_MS)
    expect(reconnectDelay(2, 0)).toBe(1_000)
    expect(reconnectDelay(3, 0)).toBe(2_000)
    expect(reconnectDelay(4, 1)).toBe(8_000)
  })

  it('не больше потолка 30 с при любом номере попытки и джиттере', () => {
    for (const attempt of [6, 7, 10, 50, 1_000]) {
      for (const r of [0, 0.3, 0.999, 1]) {
        const d = reconnectDelay(attempt, r)
        expect(d).toBeLessThanOrEqual(RECONNECT_CAP_MS)
        expect(d).toBeGreaterThanOrEqual(RECONNECT_CAP_MS / 2)
      }
    }
  })

  it('джиттер разводит задержки и держит их в [exp/2, exp]', () => {
    const values = new Set([0, 0.25, 0.5, 0.75].map((r) => reconnectDelay(3, r)))
    expect(values.size).toBe(4)
    for (const v of values) {
      expect(v).toBeGreaterThanOrEqual(2_000)
      expect(v).toBeLessThanOrEqual(4_000)
    }
  })

  it('некорректные входы приводятся к допустимым', () => {
    expect(reconnectDelay(0, 0)).toBe(reconnectDelay(1, 0))
    expect(reconnectDelay(-5, 2)).toBe(RECONNECT_BASE_MS)
  })
})

describe('closeAction', () => {
  it('4401 и 4409 — без повтора', () => {
    expect(closeAction(4401)).toEqual({ kind: 'stop', reason: 'auth' })
    expect(closeAction(4409)).toEqual({ kind: 'stop', reason: 'replaced' })
  })

  it('4429 — повтор не раньше чем через 10 с', () => {
    expect(closeAction(4429)).toEqual({ kind: 'retry', minDelayMs: RATE_LIMITED_MIN_DELAY_MS })
  })

  it.each([1000, 1001, 1006, 1008, 1009, 1011, 4000, 4408])('%i — обычный повтор', (code) => {
    expect(closeAction(code)).toEqual({ kind: 'retry', minDelayMs: 0 })
  })
})
