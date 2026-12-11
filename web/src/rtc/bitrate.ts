// Ограничения битрейта: голос — Opus ~32 кбит/с с DTX; экран — по числу участников.

/** Потолок голоса, бит/с. */
export const AUDIO_MAX_BITRATE = 32_000
/** Частота кадров экрана. */
export const SCREEN_MAX_FRAMERATE = 15

/**
 * Потолок экрана на одного получателя, бит/с. Показывающий отправляет поток каждому
 * отдельно (mesh), поэтому при 4–5 участниках потолок ниже: исходящий канал делится на 3–4.
 */
export function screenMaxBitrate(participants: number): number {
  return participants <= 3 ? 1_500_000 : 800_000
}

/**
 * Включает DTX и потолок средней скорости Opus в SDP собеседника. Параметры `a=fmtp`
 * удалённого описания говорят нашему кодеру, как слать звук, поэтому правится именно
 * входящее описание (локальное при неявном `setLocalDescription()` не правится).
 */
export function mungeOpus(sdp: string): string {
  const eol = sdp.includes('\r\n') ? '\r\n' : '\n'
  const lines = sdp.split(eol)
  const opusPts = new Set<string>()
  for (const l of lines) {
    const m = /^a=rtpmap:(\d+) opus\/48000/i.exec(l)
    if (m) opusPts.add(m[1]!)
  }
  if (opusPts.size === 0) return sdp
  const withFmtp = new Set<string>()
  const out: string[] = []
  for (const l of lines) {
    const m = /^a=fmtp:(\d+) (.*)$/.exec(l)
    if (m && opusPts.has(m[1]!)) {
      withFmtp.add(m[1]!)
      out.push(`a=fmtp:${m[1]} ${setFmtpParams(m[2]!)}`)
    } else {
      out.push(l)
    }
  }
  // У Opus без строки fmtp добавляем её сразу после rtpmap.
  const result: string[] = []
  for (const l of out) {
    result.push(l)
    const m = /^a=rtpmap:(\d+) opus\/48000/i.exec(l)
    if (m && !withFmtp.has(m[1]!)) result.push(`a=fmtp:${m[1]} ${setFmtpParams('')}`)
  }
  return result.join(eol)
}

function setFmtpParams(params: string): string {
  const map = new Map<string, string>()
  for (const p of params.split(';')) {
    const [k, v] = p.split('=')
    if (k && k.trim()) map.set(k.trim(), (v ?? '').trim())
  }
  map.set('usedtx', '1')
  map.set('maxaveragebitrate', String(AUDIO_MAX_BITRATE))
  return [...map].map(([k, v]) => `${k}=${v}`).join(';')
}

export interface SenderLimits {
  maxBitrate: number
  maxFramerate?: number
  degradationPreference?: RTCDegradationPreference
}

/** Применить ограничения к отправителю. Ошибки (ещё нет кодировок, старый браузер) — молча. */
export async function applySenderLimits(sender: RTCRtpSender, limits: SenderLimits): Promise<void> {
  try {
    const params = sender.getParameters()
    if (!params.encodings || params.encodings.length === 0) return
    const enc = params.encodings[0]!
    if (
      enc.maxBitrate === limits.maxBitrate &&
      (limits.maxFramerate === undefined || enc.maxFramerate === limits.maxFramerate)
    )
      return
    enc.maxBitrate = limits.maxBitrate
    if (limits.maxFramerate !== undefined) enc.maxFramerate = limits.maxFramerate
    if (limits.degradationPreference) {
      ;(params as RTCRtpSendParameters & { degradationPreference?: string }).degradationPreference =
        limits.degradationPreference
    }
    await sender.setParameters(params)
  } catch {
    // Не критично: без ограничения работает и так.
  }
}
