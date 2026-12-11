// Микрофон, экран, устройства и воспроизведение звука собеседников.
// Важно для Safari: getUserMedia / getDisplayMedia / play() вызываются синхронно
// из действия пользователя — без `await` перед ними.

export type MicStatus = 'idle' | 'pending' | 'live' | 'denied' | 'missing' | 'error'

/** То, что движку нужно от `navigator.mediaDevices` (подменяется на dev-странице синтетикой). */
export interface MediaDevicesLike {
  getUserMedia(constraints: MediaStreamConstraints): Promise<MediaStream>
  getDisplayMedia?(options?: DisplayMediaStreamOptions): Promise<MediaStream>
  enumerateDevices(): Promise<MediaDeviceInfo[]>
  addEventListener?(type: 'devicechange', fn: () => void): void
  removeEventListener?(type: 'devicechange', fn: () => void): void
}

export interface DeviceOption {
  id: string
  /** Пусто до выдачи разрешения на микрофон. */
  label: string
}

export function defaultMediaDevices(): MediaDevicesLike | null {
  return typeof navigator !== 'undefined' && navigator.mediaDevices ? navigator.mediaDevices : null
}

export function micConstraints(deviceId: string | null): MediaStreamConstraints {
  return {
    audio: {
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
      ...(deviceId ? { deviceId: { exact: deviceId } } : {}),
    },
    video: false,
  }
}

/** Причина отказа getUserMedia → статус микрофона. */
export function classifyMicError(e: unknown): Exclude<MicStatus, 'idle' | 'pending' | 'live'> {
  const name = typeof e === 'object' && e !== null && 'name' in e ? String(e.name) : ''
  switch (name) {
    case 'NotAllowedError':
    case 'PermissionDeniedError':
    case 'SecurityError':
      return 'denied'
    case 'NotFoundError':
    case 'DevicesNotFoundError':
    case 'OverconstrainedError':
      return 'missing'
    default:
      // NotReadableError (занято другой программой), AbortError и прочее.
      return 'error'
  }
}

/** Запросить микрофон. Вызывать синхронно из жеста: здесь нет `await` до getUserMedia. */
export function requestMic(
  md: MediaDevicesLike | null,
  deviceId: string | null,
): Promise<{ stream: MediaStream } | { error: Exclude<MicStatus, 'idle' | 'pending' | 'live'> }> {
  if (!md) return Promise.resolve({ error: 'error' })
  let p: Promise<MediaStream>
  try {
    p = md.getUserMedia(micConstraints(deviceId))
  } catch (e) {
    p = Promise.reject(e)
  }
  return p.then(
    (stream) => ({ stream }),
    (e: unknown) => {
      // Выбранного устройства больше нет — пробуем устройство по умолчанию.
      if (deviceId && classifyMicError(e) === 'missing') return requestMic(md, null)
      return { error: classifyMicError(e) }
    },
  )
}

export async function listDevices(
  md: MediaDevicesLike | null,
): Promise<{ inputs: DeviceOption[]; outputs: DeviceOption[] }> {
  if (!md) return { inputs: [], outputs: [] }
  try {
    const all = await md.enumerateDevices()
    const pick = (kind: MediaDeviceKind) =>
      all
        .filter((d) => d.kind === kind && d.deviceId !== '')
        .map((d) => ({ id: d.deviceId, label: d.label }))
    return { inputs: pick('audioinput'), outputs: pick('audiooutput') }
  } catch {
    return { inputs: [], outputs: [] }
  }
}

export function canShareScreen(md: MediaDevicesLike | null, isGuest: boolean): boolean {
  return !isGuest && !!md && typeof md.getDisplayMedia === 'function'
}

/** Запросить экран (только видео). Синхронно из жеста. */
export function requestScreen(md: MediaDevicesLike | null): Promise<MediaStream> {
  if (!md || typeof md.getDisplayMedia !== 'function')
    return Promise.reject(new Error('getDisplayMedia недоступен'))
  try {
    return md.getDisplayMedia({ video: { frameRate: 15 }, audio: false })
  } catch (e) {
    return Promise.reject(e)
  }
}

export function supportsSinkId(): boolean {
  return typeof HTMLMediaElement !== 'undefined' && 'setSinkId' in HTMLMediaElement.prototype
}

type SinkAudio = HTMLAudioElement & { setSinkId?(id: string): Promise<void> }

/**
 * Воспроизведение звука собеседников скрытыми `<audio>` вне React. При блокировке
 * автовоспроизведения сообщает `onBlocked(true)`; `resume()` — из жеста пользователя.
 */
export class AudioPlayback {
  private els = new Map<string, SinkAudio>()
  private container: HTMLElement | null = null
  private sinkId = ''
  private blocked = false

  constructor(
    private readonly onBlocked: (blocked: boolean) => void,
    private volume = 1,
  ) {}

  attach(key: string, stream: MediaStream): void {
    if (typeof document === 'undefined') return
    let el = this.els.get(key)
    if (!el) {
      el = document.createElement('audio') as SinkAudio
      el.autoplay = true
      el.setAttribute('playsinline', '')
      el.volume = this.volume
      this.ensureContainer().appendChild(el)
      this.els.set(key, el)
      if (this.sinkId && el.setSinkId) el.setSinkId(this.sinkId).catch(() => {})
    }
    if (el.srcObject !== stream) el.srcObject = stream
    this.play(el)
  }

  /** Перенести элемент на новый ключ (переназначение участника — без паузы звука). */
  rekey(from: string, to: string): void {
    const el = this.els.get(from)
    if (!el) return
    this.els.delete(from)
    this.els.set(to, el)
  }

  detach(key: string): void {
    const el = this.els.get(key)
    if (!el) return
    el.srcObject = null
    el.remove()
    this.els.delete(key)
  }

  /** Возобновить всё (синхронно из жеста: play() вызывается сразу). */
  resume(): Promise<void> {
    const all = [...this.els.values()].map((el) => el.play())
    return Promise.all(all).then(
      () => this.setBlocked(false),
      () => this.setBlocked(true),
    )
  }

  async setSink(id: string): Promise<void> {
    this.sinkId = id
    await Promise.all(
      [...this.els.values()].map((el) => (el.setSinkId ? el.setSinkId(id) : Promise.resolve())),
    )
  }

  setVolume(v: number): void {
    this.volume = v
    for (const el of this.els.values()) el.volume = v
  }

  dispose(): void {
    for (const k of [...this.els.keys()]) this.detach(k)
    this.container?.remove()
    this.container = null
    this.setBlocked(false)
  }

  private play(el: HTMLAudioElement): void {
    el.play().then(
      () => {
        if (this.blocked && [...this.els.values()].every((e) => !e.paused)) this.setBlocked(false)
      },
      (e: unknown) => {
        if (typeof e === 'object' && e !== null && 'name' in e && e.name === 'NotAllowedError')
          this.setBlocked(true)
      },
    )
  }

  private setBlocked(b: boolean): void {
    if (this.blocked === b) return
    this.blocked = b
    this.onBlocked(b)
  }

  private ensureContainer(): HTMLElement {
    if (!this.container) {
      const c = document.createElement('div')
      c.setAttribute('aria-hidden', 'true')
      c.dataset.rtcAudio = ''
      c.style.display = 'none'
      document.body.appendChild(c)
      this.container = c
    }
    return this.container
  }
}
