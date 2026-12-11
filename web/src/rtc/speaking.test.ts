import { describe, expect, it } from 'vitest'
import { SpeakingDetector, classifyQuality, lossPercent, readLinkStats } from './speaking'

describe('«говорит»: гистерезис', () => {
  it('входит по порогу входа, не выходит между порогами', () => {
    const d = new SpeakingDetector(0.04, 0.015, 400)
    expect(d.update(0.03, 0)).toBe(false) // ниже входа
    expect(d.update(0.05, 200)).toBe(true)
    expect(d.speaking).toBe(true)
    expect(d.update(0.02, 400)).toBe(false) // между порогами — держим
    expect(d.update(0.02, 2000)).toBe(false)
    expect(d.speaking).toBe(true)
  })

  it('выходит только после удержания ниже порога выхода', () => {
    const d = new SpeakingDetector(0.04, 0.015, 400)
    d.update(0.1, 0)
    expect(d.update(0.0, 200)).toBe(false) // тишина началась
    expect(d.update(0.0, 400)).toBe(false) // 200 мс
    expect(d.update(0.0, 600)).toBe(true) // 400 мс — вышли
    expect(d.speaking).toBe(false)
  })

  it('короткая пауза в речи не сбрасывает флаг', () => {
    const d = new SpeakingDetector(0.04, 0.015, 400)
    d.update(0.1, 0)
    d.update(0.0, 200)
    d.update(0.0, 400)
    expect(d.update(0.05, 500)).toBe(false) // снова речь — отсчёт тишины сброшен
    expect(d.update(0.0, 600)).toBe(false)
    expect(d.update(0.0, 900)).toBe(false)
    expect(d.update(0.0, 1000)).toBe(true)
  })

  it('null — тишина; reset сообщает о смене', () => {
    const d = new SpeakingDetector()
    expect(d.update(null, 0)).toBe(false)
    d.update(1, 0)
    expect(d.reset()).toBe(true)
    expect(d.reset()).toBe(false)
  })
})

describe('качество связи', () => {
  it('по задержке и потерям', () => {
    expect(classifyQuality({ rttMs: null, lossPct: null })).toBe('unknown')
    expect(classifyQuality({ rttMs: 40, lossPct: 0 })).toBe('good')
    expect(classifyQuality({ rttMs: 300, lossPct: 0 })).toBe('fair')
    expect(classifyQuality({ rttMs: 40, lossPct: 5 })).toBe('fair')
    expect(classifyQuality({ rttMs: 700, lossPct: 0 })).toBe('poor')
    expect(classifyQuality({ rttMs: 40, lossPct: 12 })).toBe('poor')
  })

  it('потери считаются за интервал', () => {
    expect(lossPercent(null, { lost: 5, received: 100 })).toBeNull()
    expect(lossPercent({ lost: 5, received: 100 }, { lost: 15, received: 190 })).toBe(10)
    expect(lossPercent({ lost: 5, received: 100 }, { lost: 5, received: 100 })).toBeNull()
  })

  it('разбор getStats', () => {
    const report = new Map<string, Record<string, unknown>>([
      [
        'cp',
        { type: 'candidate-pair', nominated: true, state: 'succeeded', currentRoundTripTime: 0.12 },
      ],
      [
        'in',
        {
          type: 'inbound-rtp',
          kind: 'audio',
          packetsLost: 3,
          packetsReceived: 97,
          audioLevel: 0.2,
        },
      ],
      ['ms', { type: 'media-source', kind: 'audio', audioLevel: 0.07 }],
    ])
    const s = readLinkStats(report as unknown as RTCStatsReport)
    expect(s.rttMs).toBeCloseTo(120)
    expect(s.audioIn).toEqual({ lost: 3, received: 97 })
    expect(s.inboundLevel).toBe(0.2)
    expect(s.outboundLevel).toBe(0.07)
  })
})
