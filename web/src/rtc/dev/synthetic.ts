// Синтетические устройства для dev-страницы: «микрофон» — осциллятор с паузами (чтобы
// работал индикатор «говорит» и не было эха от нескольких участников в одной вкладке),
// «экран» — canvas.captureStream. Можно переключиться на настоящие устройства.

import type { MediaDevicesLike } from '../media'

export type MicFailure = 'none' | 'denied' | 'missing' | 'busy'

export interface SyntheticOptions {
  /** Базовая частота «голоса», Гц. */
  frequency: number
  label: string
  realMic: boolean
  realScreen: boolean
  /** Чем ответит следующий запрос микрофона. */
  micFailure: MicFailure
}

let ctx: AudioContext | null = null
function audioContext(): AudioContext {
  if (!ctx) ctx = new AudioContext()
  if (ctx.state === 'suspended') void ctx.resume()
  return ctx
}

export class SyntheticDevices implements MediaDevicesLike {
  readonly opts: SyntheticOptions
  lastMicTrack: MediaStreamTrack | null = null
  lastScreenTrack: MediaStreamTrack | null = null
  private devListeners = new Set<() => void>()

  constructor(opts: SyntheticOptions) {
    this.opts = opts
  }

  getUserMedia(c: MediaStreamConstraints): Promise<MediaStream> {
    const f = this.opts.micFailure
    if (f !== 'none') {
      const name =
        f === 'denied' ? 'NotAllowedError' : f === 'missing' ? 'NotFoundError' : 'NotReadableError'
      return Promise.reject(new DOMException('синтетический отказ', name))
    }
    if (this.opts.realMic) return navigator.mediaDevices.getUserMedia(c)
    const audio = typeof c.audio === 'object' ? c.audio : {}
    const dev = audio.deviceId
    const id = typeof dev === 'object' && dev && 'exact' in dev ? String(dev.exact) : 'synthetic-a'
    const mult = id === 'synthetic-b' ? 1.5 : 1
    const stream = this.oscillator(this.opts.frequency * mult, id)
    this.lastMicTrack = stream.getAudioTracks()[0] ?? null
    return Promise.resolve(stream)
  }

  getDisplayMedia(o?: DisplayMediaStreamOptions): Promise<MediaStream> {
    if (this.opts.realScreen) return navigator.mediaDevices.getDisplayMedia(o)
    const canvas = document.createElement('canvas')
    canvas.width = 1280
    canvas.height = 720
    const g = canvas.getContext('2d')!
    let frame = 0
    const draw = () => {
      frame++
      g.fillStyle = `hsl(${(frame * 2) % 360} 40% 20%)`
      g.fillRect(0, 0, canvas.width, canvas.height)
      g.fillStyle = 'white'
      g.font = '64px sans-serif'
      g.fillText(`${this.opts.label} · экран · ${new Date().toLocaleTimeString()}`, 60, 360)
      g.fillRect((frame * 8) % canvas.width, 600, 80, 80)
    }
    draw()
    const timer = setInterval(draw, 1000 / 15)
    const stream = canvas.captureStream(15)
    const track = stream.getVideoTracks()[0]!
    track.addEventListener('ended', () => clearInterval(timer))
    this.lastScreenTrack = track
    return Promise.resolve(stream)
  }

  async enumerateDevices(): Promise<MediaDeviceInfo[]> {
    if (this.opts.realMic) return navigator.mediaDevices.enumerateDevices()
    const mk = (deviceId: string, kind: MediaDeviceKind, label: string) =>
      ({ deviceId, kind, label, groupId: 'syn', toJSON: () => ({}) }) as MediaDeviceInfo
    return [
      mk('synthetic-a', 'audioinput', `Синтетика ${this.opts.frequency} Гц`),
      mk('synthetic-b', 'audioinput', `Синтетика ${this.opts.frequency * 1.5} Гц`),
      mk('default', 'audiooutput', 'Вывод по умолчанию'),
    ]
  }

  addEventListener(_type: 'devicechange', fn: () => void): void {
    this.devListeners.add(fn)
  }

  removeEventListener(_type: 'devicechange', fn: () => void): void {
    this.devListeners.delete(fn)
  }

  /** Чем ответит следующий запрос микрофона. */
  setMicFailure(v: MicFailure): void {
    this.opts.micFailure = v
  }

  /** Имитация отключения микрофона: дорожка завершается (как при выдёргивании гарнитуры). */
  unplugMic(): void {
    const t = this.lastMicTrack
    if (!t) return
    t.stop()
    t.dispatchEvent(new Event('ended'))
    for (const fn of this.devListeners) fn()
  }

  /** Имитация кнопки браузера «Закрыть доступ» у демонстрации. */
  endScreen(): void {
    const t = this.lastScreenTrack
    if (!t) return
    t.stop()
    t.dispatchEvent(new Event('ended'))
  }

  private oscillator(freq: number, id: string): MediaStream {
    const ac = audioContext()
    const osc = ac.createOscillator()
    osc.frequency.value = freq
    const gain = ac.createGain()
    gain.gain.value = 0
    const dest = ac.createMediaStreamDestination()
    osc.connect(gain).connect(dest)
    osc.start()
    // «Реплики»: 1,2 с звука, затем 1,5–3 с тишины.
    let on = false
    let timer: ReturnType<typeof setTimeout>
    const flip = () => {
      on = !on
      gain.gain.setTargetAtTime(on ? 0.3 : 0, ac.currentTime, 0.02)
      timer = setTimeout(flip, on ? 1200 : 1500 + Math.random() * 1500)
    }
    timer = setTimeout(flip, Math.random() * 1000)
    const track = dest.stream.getAudioTracks()[0]!
    Object.defineProperty(track, 'getSettings', { value: () => ({ deviceId: id }) })
    track.addEventListener('ended', () => {
      clearTimeout(timer)
      osc.stop()
    })
    const origStop = track.stop.bind(track)
    track.stop = () => {
      clearTimeout(timer)
      try {
        osc.stop()
      } catch {
        // уже остановлен
      }
      origStop()
    }
    return dest.stream
  }
}
