import { expect, type BrowserContext, type Page } from '@playwright/test'

/**
 * Тестовая инструментовка WebRTC (приложение не меняется): до загрузки страницы
 * конструктор RTCPeerConnection подменяется обёрткой, которая складывает созданные
 * соединения в `window.__pcs`. Так тест читает getStats() и отправители движка звонка.
 */
export async function installPeerConnectionProbe(context: BrowserContext): Promise<void> {
  await context.addInitScript(() => {
    const w = window as unknown as { __pcs?: RTCPeerConnection[] }
    const Native = window.RTCPeerConnection
    if (!Native || w.__pcs) return
    w.__pcs = []
    class Probed extends Native {
      constructor(config?: RTCConfiguration) {
        super(config)
        w.__pcs!.push(this)
      }
    }
    Object.defineProperty(window, 'RTCPeerConnection', {
      value: Probed,
      configurable: true,
      writable: true,
    })
  })
}

/** Сводка входящего звука по живым соединениям страницы. */
export interface InboundAudio {
  /** Живых соединений (не closed). */
  peers: number
  /** По соединению: принятые пакеты, байты и накопленная энергия звука. */
  inbound: { packets: number; bytes: number; energy: number }[]
}

export async function inboundAudio(page: Page): Promise<InboundAudio> {
  return page.evaluate(async () => {
    const pcs = ((window as unknown as { __pcs?: RTCPeerConnection[] }).__pcs ?? []).filter(
      (pc) => pc.connectionState !== 'closed',
    )
    const inbound = []
    for (const pc of pcs) {
      let packets = 0
      let bytes = 0
      let energy = 0
      const stats = await pc.getStats()
      stats.forEach((s: Record<string, unknown>) => {
        if (s.type === 'inbound-rtp' && s.kind === 'audio') {
          packets += Number(s.packetsReceived ?? 0)
          bytes += Number(s.bytesReceived ?? 0)
          energy += Number(s.totalAudioEnergy ?? 0)
        }
      })
      inbound.push({ packets, bytes, energy })
    }
    return { peers: pcs.length, inbound }
  })
}

/**
 * Ждёт, что страница получает звук от `peers` собеседников: у каждого из стольких
 * соединений растут принятые пакеты и байты аудио.
 */
export async function expectAudioFlowing(
  page: Page,
  peers: number,
  timeout = 30_000,
): Promise<void> {
  const first = await waitForPeers(page, peers, timeout)
  await expect
    .poll(
      async () => {
        const now = await inboundAudio(page)
        return now.inbound.filter(
          (s, i) =>
            s.packets > (first.inbound[i]?.packets ?? 0) &&
            s.bytes > (first.inbound[i]?.bytes ?? 0),
        ).length
      },
      { timeout, message: `inbound audio grows from ${peers} peer(s)` },
    )
    .toBeGreaterThanOrEqual(peers)
}

async function waitForPeers(page: Page, peers: number, timeout: number): Promise<InboundAudio> {
  await expect
    .poll(async () => (await inboundAudio(page)).peers, {
      timeout,
      message: `${peers} live RTCPeerConnection(s)`,
    })
    .toBeGreaterThanOrEqual(peers)
  return inboundAudio(page)
}

/** Состояние микрофона в отправителях: enabled у аудиотреков всех соединений. */
export async function outgoingMicEnabled(page: Page): Promise<boolean[]> {
  return page.evaluate(() => {
    const pcs = ((window as unknown as { __pcs?: RTCPeerConnection[] }).__pcs ?? []).filter(
      (pc) => pc.connectionState !== 'closed',
    )
    return pcs.flatMap((pc) =>
      pc
        .getSenders()
        .filter((s) => s.track?.kind === 'audio')
        .map((s) => s.track!.enabled),
    )
  })
}

/** Сумма накопленной энергии входящего звука (растёт, пока собеседник не молчит). */
export async function totalInboundEnergy(page: Page): Promise<number> {
  const s = await inboundAudio(page)
  return s.inbound.reduce((sum, x) => sum + x.energy, 0)
}
