// Маленькая плавающая dev-панель подставного WebSocket: текущий статус соединения и
// кнопки сценариев. Без React — чтобы не зависеть от дерева приложения.

import { ws, type WsStatus } from '../../ws'
import styles from './panel.module.css'
import { scenarios, wsTransport, type ScenarioName } from './scenarios'

const COLLAPSED_KEY = 'stream.mock.ws.panel.collapsed'

const BUTTONS: { label: string; scenario: ScenarioName }[] = [
  { label: 'Написал', scenario: 'peerMessage' },
  { label: 'Реакция', scenario: 'peerReaction' },
  { label: 'Прочитал', scenario: 'peerRead' },
  { label: 'Печатает…', scenario: 'peerTyping' },
  { label: 'Вошёл в сеть', scenario: 'peerOnline' },
  { label: 'Ушёл из сети', scenario: 'peerOffline' },
  { label: 'Вызов', scenario: 'incomingCall' },
  { label: 'Обрыв 1006', scenario: 'drop' },
  { label: 'Сессия 4401', scenario: 'authLost' },
  { label: 'Лимит 4429', scenario: 'rateLimited' },
  { label: 'Гость', scenario: 'guest' },
  { label: 'Гость: плохой токен', scenario: 'guestBadToken' },
  { label: 'Гость: звонок закончился', scenario: 'guestCallEnded' },
  { label: 'Гость: вышел сам (call.leave)', scenario: 'guestLeave' },
  { label: 'Гость: вытеснен 4409', scenario: 'guestReplaced' },
  { label: 'Гость: отозвать ссылку', scenario: 'guestRevokeLink' },
  { label: 'Гость: сбросить ссылки', scenario: 'guestResetLinks' },
  { label: 'Пользователь', scenario: 'user' },
]

/** Статус по-человечески. */
export function describeStatus(s: WsStatus): string {
  switch (s.kind) {
    case 'idle':
      return 'не подключён'
    case 'connecting':
      return 'подключается'
    case 'open':
      return 'на связи'
    case 'reconnecting': {
      if (s.nextAt === null) return `повтор #${s.attempt}…`
      const sec = Math.max(0, Math.ceil((s.nextAt - Date.now()) / 1000))
      return `повтор #${s.attempt} через ${sec} с`
    }
    case 'offline':
      return 'нет сети'
    case 'closed':
      return s.reason === 'auth' ? 'закрыт: 4401' : 'закрыт: 4409'
  }
}

function readCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSED_KEY) !== '0'
  } catch {
    return true
  }
}

function writeCollapsed(value: boolean): void {
  try {
    localStorage.setItem(COLLAPSED_KEY, value ? '1' : '0')
  } catch {
    // Не страшно: панель просто откроется свёрнутой.
  }
}

/** Монтирует панель в body; возвращает функцию снятия. */
export function mountPanel(): () => void {
  const root = document.createElement('div')
  root.className = styles.panel ?? ''
  root.setAttribute('aria-label', 'Подставной WebSocket')
  root.dataset.mockWsPanel = ''

  const header = document.createElement('button')
  header.type = 'button'
  header.className = styles.header ?? ''
  const dot = document.createElement('span')
  dot.className = styles.dot ?? ''
  const label = document.createElement('span')
  label.className = styles.status ?? ''
  header.append(dot, label)

  const buttons = document.createElement('div')
  buttons.className = styles.buttons ?? ''

  const run = (name: ScenarioName) => {
    try {
      scenarios[name]()
      console.info(`[mock] ws scenario: ${name}`)
    } catch (err) {
      console.warn(`[mock] ws scenario ${name} failed:`, err instanceof Error ? err.message : err)
    }
  }
  for (const { label: text, scenario } of BUTTONS) {
    const b = document.createElement('button')
    b.type = 'button'
    b.className = styles.button ?? ''
    b.textContent = text
    b.addEventListener('click', () => run(scenario))
    buttons.append(b)
  }
  const transportButton = document.createElement('button')
  transportButton.type = 'button'
  transportButton.className = styles.button ?? ''
  transportButton.textContent =
    wsTransport.get() === 'mock' ? 'Транспорт: подставной' : 'Транспорт: настоящий'
  transportButton.title = 'Переключить транспорт WebSocket (перезагрузит страницу)'
  transportButton.addEventListener('click', () =>
    wsTransport.set(wsTransport.get() === 'mock' ? 'real' : 'mock'),
  )
  buttons.append(transportButton)

  let collapsed = readCollapsed()
  const applyCollapsed = () => {
    buttons.hidden = collapsed
    header.setAttribute('aria-expanded', String(!collapsed))
  }
  header.addEventListener('click', () => {
    collapsed = !collapsed
    writeCollapsed(collapsed)
    applyCollapsed()
  })
  applyCollapsed()

  const render = () => {
    const s = ws.status()
    dot.dataset.kind = s.kind
    label.textContent = `WS: ${describeStatus(s)}`
  }
  render()
  const off = ws.subscribeStatus(render)
  // Обратный отсчёт до повтора.
  const timer = setInterval(render, 1000)

  root.append(header, buttons)
  document.body.append(root)
  return () => {
    off()
    clearInterval(timer)
    root.remove()
  }
}
