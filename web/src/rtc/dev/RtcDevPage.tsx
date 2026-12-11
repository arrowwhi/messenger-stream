import { useEffect, useReducer, useRef, useState } from 'react'
import { type CallEngine, createCallEngine, useCallStore } from '@/rtc'
import { BroadcastRoomHub } from './broadcast'
import type { DevSignalingChannel } from './clientChannel'
import { connectToRoom } from './memory'
import { MockRoom, type RoomIdentity } from './room'
import { type MicFailure, SyntheticDevices } from './synthetic'
import styles from './RtcDev.module.css'

const PEOPLE: RoomIdentity[] = [
  { key: 'u1', userId: 1, name: 'Анна', isGuest: false },
  { key: 'u2', userId: 2, name: 'Олег', isGuest: false },
  { key: 'u3', userId: 3, name: 'Мария', isGuest: false },
  { key: 'u4', userId: 4, name: 'Дмитрий', isGuest: false },
  { key: 'u5', userId: 5, name: 'Катя', isGuest: false },
  { key: 'u6', userId: 6, name: 'Сергей', isGuest: false },
]

interface DevPeer {
  key: number
  identity: RoomIdentity
  channel: DevSignalingChannel
  devices: SyntheticDevices
  engine: CallEngine
  log: string[]
  createdAt: number
}

type Mode = 'memory' | 'broadcast'

// Комната и хаб живут вне React: StrictMode не должен создавать их дважды.
const memoryRoom = new MockRoom({ chatId: 10 })
let hub: BroadcastRoomHub | null = null
let peerSeq = 0
let guestSeq = 0

function pushLog(p: DevPeer, line: string) {
  p.log.unshift(`${new Date().toLocaleTimeString()} ${line}`)
  if (p.log.length > 60) p.log.length = 60
}

/** Dev-страница движка звонка /__rtc — только в режиме разработки. */
export function RtcDevPage() {
  const [mode, setMode] = useState<Mode>('memory')
  const [peers, setPeers] = useState<DevPeer[]>([])
  const [who, setWho] = useState('auto')
  const [withoutMic, setWithoutMic] = useState(false)
  const [realMic, setRealMic] = useState(false)
  const [realScreen, setRealScreen] = useState(false)
  const [, rerender] = useReducer((x: number) => x + 1, 0)

  useEffect(() => {
    const t = setInterval(rerender, 1000)
    return () => clearInterval(t)
  }, [])

  // Для отладки и замеров из консоли: window.__rtcDev.peers[0].engine.debug.links()
  useEffect(() => {
    ;(globalThis as { __rtcDev?: unknown }).__rtcDev = { peers, room: memoryRoom, hub }
  }, [peers])

  const add = () => {
    if (mode === 'broadcast' && !hub) hub = new BroadcastRoomHub({ chatId: 10 })
    const used = new Set(peers.map((p) => p.identity.key))
    let identity: RoomIdentity
    if (who === 'guest') {
      guestSeq++
      identity = {
        key: `g${Date.now()}-${guestSeq}`,
        userId: null,
        name: `Гость ${guestSeq}`,
        isGuest: true,
      }
    } else if (who === 'auto') {
      identity = PEOPLE.find((p) => !used.has(p.key)) ?? PEOPLE[0]!
    } else {
      identity = PEOPLE.find((p) => p.key === who)!
    }
    const n = ++peerSeq
    const channel = mode === 'memory' ? connectToRoom(memoryRoom, identity) : hub!.connect(identity)
    const devices = new SyntheticDevices({
      frequency: 180 + n * 60,
      label: identity.name,
      realMic,
      realScreen,
      micFailure: 'none',
    })
    const peer: DevPeer = {
      key: n,
      identity,
      channel,
      devices,
      log: [],
      createdAt: performance.now(),
      engine: createCallEngine({
        signaling: channel,
        getIceServers: () => Promise.resolve({ ice_servers: [], ttl: 3600 }),
        mediaDevices: devices,
        audioVolume: 0,
        log: (m) => pushLog(peer, m),
      }),
    }
    peer.engine.onEvent((e) => pushLog(peer, `event ${JSON.stringify(e)}`))
    channel.connect()
    // join — синхронно из обработчика нажатия (жест для getUserMedia).
    void peer.engine.join(identity.isGuest ? { guest: true } : { chatId: 10 }, { withoutMic })
    setPeers((list) => [...list, peer])
  }

  const remove = (p: DevPeer) => {
    void p.engine.leave().then(() => p.engine.dispose())
    setPeers((list) => list.filter((x) => x !== p))
  }

  const room = mode === 'memory' ? memoryRoom : hub?.room
  const totals = peers.reduce(
    (a, p) => {
      const c = p.engine.debug.counters
      a.tickMs += c.tickMs
      a.statsMs += c.statsMs
      a.ticks += c.ticks
      a.offers += c.offersSent
      a.restarts += c.iceRestarts
      a.recreations += c.recreations
      a.reassign += c.reassignments
      return a
    },
    { tickMs: 0, statsMs: 0, ticks: 0, offers: 0, restarts: 0, recreations: 0, reassign: 0 },
  )
  const mem = (performance as Performance & { memory?: { usedJSHeapSize: number } }).memory

  return (
    <div className={styles.page}>
      <div className={styles.bar}>
        <h1 className={styles.title}>Движок звонка · /__rtc</h1>
        <label>
          Транспорт{' '}
          <select
            value={mode}
            disabled={peers.length > 0}
            onChange={(e) => setMode(e.target.value as Mode)}
          >
            <option value="memory">в памяти (одна вкладка)</option>
            <option value="broadcast">BroadcastChannel (вкладки)</option>
          </select>
        </label>
        <select value={who} onChange={(e) => setWho(e.target.value)} aria-label="Кто входит">
          <option value="auto">следующий пользователь</option>
          {PEOPLE.map((p) => (
            <option key={p.key} value={p.key}>
              {p.name}
            </option>
          ))}
          <option value="guest">гость</option>
        </select>
        <label>
          <input
            type="checkbox"
            checked={withoutMic}
            onChange={(e) => setWithoutMic(e.target.checked)}
          />{' '}
          без микрофона
        </label>
        <label>
          <input type="checkbox" checked={realMic} onChange={(e) => setRealMic(e.target.checked)} />{' '}
          настоящий микрофон
        </label>
        <label>
          <input
            type="checkbox"
            checked={realScreen}
            onChange={(e) => setRealScreen(e.target.checked)}
          />{' '}
          настоящий экран
        </label>
        <button type="button" onClick={add} data-testid="add">
          Добавить участника
        </button>
      </div>

      <div className={styles.panel}>
        <div className={styles.row}>
          <b>Комната:</b>
          {room ? (
            <>
              <span>call {room.callId?.slice(0, 8) ?? '—'}</span>
              <span>мест {room.places.size}/5</span>
              <span>экран {room.sharer?.slice(0, 6) ?? '—'}</span>
              {mode === 'broadcast' && <span>(эта вкладка — хозяин комнаты)</span>}
            </>
          ) : (
            <span className={styles.muted}>комнату держит другая вкладка</span>
          )}
        </div>
        {room && (
          <div className={styles.row}>
            {room.peers().map((p) => (
              <span key={p.peer_id}>
                {p.name} {p.peer_id.slice(0, 6)}
                {p.reconnecting ? ' (удержание)' : ''}{' '}
                <button type="button" onClick={() => room.kick(p.peer_id)}>
                  вывести
                </button>
              </span>
            ))}
          </div>
        )}
        <div className={styles.row} data-testid="totals">
          <b>Замеры:</b>
          <span>
            таймер «говорит» {(totals.tickMs / Math.max(1, totals.ticks)).toFixed(3)} мс/тик
          </span>
          <span>getStats всего {totals.statsMs.toFixed(0)} мс</span>
          <span>offer {totals.offers}</span>
          <span>ICE restart {totals.restarts}</span>
          <span>пересозданий {totals.recreations}</span>
          <span>переназначений {totals.reassign}</span>
          {mem && <span>куча JS {(mem.usedJSHeapSize / 1e6).toFixed(1)} МБ</span>}
        </div>
      </div>

      <div className={styles.grid}>
        {peers.map((p) => (
          <PeerCard key={p.key} peer={p} onRemove={() => remove(p)} />
        ))}
      </div>
    </div>
  )
}

function PeerCard({ peer, onRemove }: { peer: DevPeer; onRemove: () => void }) {
  const s = useCallStore(peer.engine.store, (x) => x)
  const { engine, channel, devices } = peer
  const [listen, setListen] = useState(false)
  const [failure, setFailure] = useState<MicFailure>('none')
  const videoRef = useRef<HTMLVideoElement>(null)

  useEffect(() => {
    if (videoRef.current) videoRef.current.srcObject = s.screen.stream
  }, [s.screen.stream])

  const links = engine.debug.links()
  const c = engine.debug.counters
  const self = s.participants.find((p) => p.isSelf)

  return (
    <div className={styles.card} data-testid={`peer-${peer.identity.name}`}>
      <div className={styles.cardHead}>
        <span>
          {peer.identity.name} · {s.selfPeerId?.slice(0, 6) ?? '—'}
        </span>
        <span data-testid="phase">
          {s.phase}
          {s.endReason
            ? ` (${s.endReason}${s.serverEndReason ? `/${s.serverEndReason}` : ''})`
            : ''}
        </span>
      </div>
      <div className={styles.row}>
        канал: {channel.online ? 'есть' : 'нет'} · микрофон: {s.mic.status}
        {s.mic.muted ? ' (выкл)' : ''} · говорю: {self?.speaking ? 'да' : 'нет'}
        {s.audioBlocked && <b className={styles.bad}> звук заблокирован</b>}
        {s.error && <span className={styles.bad}> ошибка: {s.error.code}</span>}
      </div>
      <div className={styles.row}>
        <button type="button" onClick={() => engine.setMuted(!s.mic.muted)}>
          {s.mic.muted ? 'Вкл. микрофон' : 'Выкл. микрофон'}
        </button>
        <button type="button" onClick={() => void engine.retryMic()}>
          Повторить микрофон
        </button>
        <select
          value={failure}
          onChange={(e) => {
            const v = e.target.value as MicFailure
            setFailure(v)
            devices.setMicFailure(v)
          }}
          aria-label="Ответ на запрос микрофона"
        >
          <option value="none">разрешить</option>
          <option value="denied">отказ</option>
          <option value="missing">нет устройства</option>
          <option value="busy">занято</option>
        </select>
        <button type="button" onClick={() => devices.unplugMic()}>
          Выдернуть микрофон
        </button>
      </div>
      <div className={styles.row}>
        <select
          value={s.mic.selectedId ?? ''}
          onChange={(e) => void engine.setInputDevice(e.target.value)}
          aria-label="Микрофон"
        >
          {s.mic.devices.map((d) => (
            <option key={d.id} value={d.id}>
              {d.label || d.id}
            </option>
          ))}
        </select>
        <select
          value={s.output.selectedId ?? ''}
          disabled={!s.output.supported}
          onChange={(e) => void engine.setOutputDevice(e.target.value)}
          aria-label="Вывод"
        >
          <option value="">вывод{s.output.supported ? '' : ' (не поддерживается)'}</option>
          {s.output.devices.map((d) => (
            <option key={d.id} value={d.id}>
              {d.label || d.id}
            </option>
          ))}
        </select>
        <label>
          <input
            type="checkbox"
            checked={listen}
            onChange={(e) => {
              setListen(e.target.checked)
              engine.debug.setVolume(e.target.checked ? 1 : 0)
            }}
          />{' '}
          слушать
        </label>
        {s.audioBlocked && (
          <button type="button" onClick={() => void engine.resumeAudio()}>
            Включить звук
          </button>
        )}
      </div>
      <div className={styles.row}>
        <button
          type="button"
          disabled={!s.screen.canShareScreen}
          onClick={() => void engine.startScreenShare()}
        >
          Показать экран
        </button>
        <button type="button" onClick={() => engine.stopScreenShare()}>
          Остановить
        </button>
        <button type="button" onClick={() => devices.endScreen()}>
          «Закрыть доступ» (ended)
        </button>
      </div>
      <div className={styles.row}>
        <button type="button" onClick={() => channel.drop()} disabled={!channel.online}>
          Обрыв канала
        </button>
        <button type="button" onClick={() => channel.connect()} disabled={channel.online}>
          Вернуть (recovered)
        </button>
        <button type="button" onClick={() => void engine.leave()}>
          Выйти
        </button>
        <button type="button" onClick={() => void engine.rejoin()}>
          Войти заново
        </button>
        <button type="button" onClick={onRemove}>
          Убрать
        </button>
      </div>

      <table className={styles.table}>
        <thead>
          <tr>
            <th>участник</th>
            <th>связь</th>
            <th>ICE</th>
            <th>говорит</th>
            <th>качество</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {s.participants
            .filter((p) => !p.isSelf)
            .map((p) => {
              const l = links.find((x) => x.peerId === p.peerId)
              return (
                <tr key={p.userId ?? p.peerId}>
                  <td>
                    {p.name} {p.peerId.slice(0, 6)}
                    {p.muted ? ' (выкл)' : ''}
                    {!p.micAvailable ? ' (без мик.)' : ''}
                  </td>
                  <td className={p.connection === 'connected' ? undefined : styles.bad}>
                    {p.connection}
                  </td>
                  <td>{l ? `${l.ice}/${l.signaling}` : '—'}</td>
                  <td className={p.speaking ? styles.speaking : undefined}>
                    {p.speaking ? 'да' : '—'}
                  </td>
                  <td>{p.quality}</td>
                  <td>
                    <button type="button" onClick={() => engine.debug.simulateIceFailure(p.peerId)}>
                      сбой ICE
                    </button>
                    <button type="button" onClick={() => engine.debug.recreate(p.peerId)}>
                      пересоздать
                    </button>
                  </td>
                </tr>
              )
            })}
        </tbody>
      </table>

      {s.screen.sharerPeerId && (
        <div>
          <div className={styles.muted}>
            экран: {s.participants.find((p) => p.peerId === s.screen.sharerPeerId)?.name ?? '?'}
          </div>
          <video ref={videoRef} className={styles.video} autoPlay muted playsInline />
        </div>
      )}

      <div className={styles.muted}>
        offer {c.offersSent} · answer {c.answersSent} · проигнор. {c.offersIgnored} · ICE restart{' '}
        {c.iceRestarts} · пересозд. {c.recreations} · переназнач. {c.reassignments} · канд.
        отброшено {c.candidatesDropped} · кадров ↑{channel.sent} ↓{channel.received}
      </div>
      <pre className={styles.log}>{peer.log.join('\n')}</pre>
    </div>
  )
}
