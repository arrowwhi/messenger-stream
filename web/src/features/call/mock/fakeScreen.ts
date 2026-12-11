// Поддельный «экран» для витрины: поток из <canvas> с подписью и часами, чтобы
// область показа экрана проигрывала настоящий <video>. Цвета — из токенов темы.

export interface FakeScreen {
  stream: MediaStream
  stop: () => void
}

function token(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

/** null — браузер (или jsdom) не умеет captureStream. */
export function createFakeScreen(label: string): FakeScreen | null {
  const canvas = document.createElement('canvas')
  if (typeof canvas.captureStream !== 'function') return null
  canvas.width = 1280
  canvas.height = 800
  const ctx = canvas.getContext('2d')
  if (!ctx) return null

  const draw = () => {
    ctx.fillStyle = token('--bg-subtle')
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.fillStyle = token('--bg-surface')
    ctx.fillRect(0, 0, canvas.width, 56)
    ctx.fillStyle = token('--bg-raised')
    ctx.fillRect(48, 104, 520, 640)
    ctx.fillRect(608, 104, 624, 300)
    ctx.fillRect(608, 444, 624, 300)
    ctx.fillStyle = token('--text-secondary')
    ctx.font = '600 40px system-ui, sans-serif'
    ctx.fillText(label, 88, 180)
    ctx.font = '400 28px system-ui, sans-serif'
    ctx.fillText(new Date().toLocaleTimeString('ru-RU'), 88, 240)
  }
  draw()
  const timer = window.setInterval(draw, 1000)
  const stream = canvas.captureStream(5)
  return {
    stream,
    stop: () => {
      window.clearInterval(timer)
      stream.getTracks().forEach((track) => track.stop())
    },
  }
}
