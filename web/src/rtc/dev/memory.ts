// Транспорт «в памяти»: несколько движков в одной вкладке ходят в одну MockRoom.

import { DevSignalingChannel } from './clientChannel'
import { MockRoom, type RoomConn, type RoomIdentity, type RoomServerFrame } from './room'

let connSeq = 0

/** Подключить клиента к комнате. Канал ещё офлайн — вызовите `connect()`. */
export function connectToRoom(room: MockRoom, identity: RoomIdentity): DevSignalingChannel {
  let conn: RoomConn
  const open = (): RoomConn => {
    const c: RoomConn = {
      id: `m${++connSeq}`,
      identity,
      deliver: (frame: RoomServerFrame) => {
        // Кадры старого (оборванного) соединения до клиента не доходят.
        if (conn === c) channel.receive(frame)
      },
    }
    conn = c
    return c
  }
  open()
  const channel: DevSignalingChannel = new DevSignalingChannel({
    post: (frame) => room.handle(conn, frame),
    disconnect: () => {
      room.disconnect(conn)
      open()
    },
    reconnect: () => {},
    calls: () => room.summaries(),
    userId: identity.userId,
  })
  return channel
}
