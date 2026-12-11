import { describe, expect, it } from 'vitest'
import {
  type MediaDevicesLike,
  canShareScreen,
  classifyMicError,
  micConstraints,
  requestMic,
} from './media'
import { signalingErrorCode, SignalingError } from './signaling'

const err = (name: string) => Object.assign(new Error(name), { name })

describe('микрофон', () => {
  it('причины отказа', () => {
    expect(classifyMicError(err('NotAllowedError'))).toBe('denied')
    expect(classifyMicError(err('SecurityError'))).toBe('denied')
    expect(classifyMicError(err('NotFoundError'))).toBe('missing')
    expect(classifyMicError(err('OverconstrainedError'))).toBe('missing')
    expect(classifyMicError(err('NotReadableError'))).toBe('error')
    expect(classifyMicError('что-то')).toBe('error')
  })

  it('шумоподавление, эхо и АРУ включены; устройство — exact', () => {
    const c = micConstraints('dev1')
    expect(c.audio).toMatchObject({
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
      deviceId: { exact: 'dev1' },
    })
    expect(micConstraints(null).audio).not.toHaveProperty('deviceId')
  })

  it('getUserMedia вызывается синхронно (жест), пропавшее устройство — переход на умолчание', async () => {
    const calls: MediaStreamConstraints[] = []
    const md: MediaDevicesLike = {
      getUserMedia(c) {
        calls.push(c)
        const audio = c.audio as MediaTrackConstraints
        return audio.deviceId
          ? Promise.reject(err('NotFoundError'))
          : Promise.resolve({ id: 'ok' } as unknown as MediaStream)
      },
      enumerateDevices: () => Promise.resolve([]),
    }
    const p = requestMic(md, 'gone')
    expect(calls).toHaveLength(1) // без await перед getUserMedia
    expect(await p).toEqual({ stream: { id: 'ok' } })
    expect(calls).toHaveLength(2)
  })

  it('нет mediaDevices — ошибка, без исключения', async () => {
    expect(await requestMic(null, null)).toEqual({ error: 'error' })
  })

  it('экран: гостю и без getDisplayMedia нельзя', () => {
    const md: MediaDevicesLike = {
      getUserMedia: () => Promise.reject(err('x')),
      enumerateDevices: () => Promise.resolve([]),
    }
    expect(canShareScreen(md, false)).toBe(false)
    const withDisplay = { ...md, getDisplayMedia: () => Promise.reject(err('x')) }
    expect(canShareScreen(withDisplay, false)).toBe(true)
    expect(canShareScreen(withDisplay, true)).toBe(false)
  })
})

describe('ошибки сигнального канала', () => {
  it('код протокола из любого объекта с code', () => {
    expect(signalingErrorCode(new SignalingError('room_full'))).toBe('room_full')
    expect(signalingErrorCode({ code: 'screen_busy' })).toBe('screen_busy')
    expect(signalingErrorCode({ code: 'whatever' })).toBeNull()
    expect(signalingErrorCode(new Error('disconnected'))).toBeNull()
    expect(signalingErrorCode(null)).toBeNull()
  })
})
