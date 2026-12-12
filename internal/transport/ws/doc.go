// Package ws — WebSocket-транспорт на адресах /ws (пользователь, сессия из
// cookie) и /ws/guest (гость, первым кадром guest.auth); библиотека
// coder/websocket. Протокол — api/PROTOCOL.md, обзор и лимиты —
// docs/ARCHITECTURE.md (§6).
//
// Состав:
//   - hub.go — Hub: реестр «пользователь → соединения» и «место гостя →
//     соединение» в памяти, лимиты подключений, рассылка событий
//     (реализует realtime.Publisher и realtime.Offerer — доставку с
//     отказом для call.signal), CloseConn/CloseSession, остановка с коротким
//     дренажом очередей перед 1001;
//   - serve.go — приём соединений: сессия или guest.auth, апгрейд, ready,
//     цикл чтения;
//   - conn.go — соединение: ограниченная очередь исходящих, один писатель,
//     закрытие с коротким рукопожатием и принудительным разрывом;
//   - command.go — конверт команд, маршрутизация по типу, ack/error,
//     DecodePayload, встроенный ping;
//   - typing.go — команда typing → chat.typing участникам чата;
//   - call_handlers.go — RegisterCalls: команды звонка (call.join, leave,
//     signal со своим лимитом частоты, media, screen.start/stop,
//     chat.send, личный вызов invite/accept/decline/cancel), ConnectionLost
//     при отключении, ready.calls и ready.ringing через порт CallService
//     (usecase call.Signaling); гость входит call.join {} в звонок своей
//     сессии;
//   - guest_close.go — закрытие соединений гостей с погасшей сессией (порт
//     call.GuestConns: CloseGuestPeer, CloseGuestCall) кодом 4401 после уже
//     поставленных кадров и ответа на текущую команду;
//   - sessions.go — RunSessionCheck: раз в несколько минут сверяет сессии
//     живых соединений с хранилищем (порт SessionChecker) и закрывает кодом
//     4401 соединения исчезнувших (сброс пароля другим процессом, истечение);
//   - limiter.go — token bucket частоты кадров и счётчик отказов;
//   - ports.go — порты хаба (Authenticator, GuestAuthenticator, ReadyProvider,
//     MemberStore, SessionChecker) и заглушки гостей и ready (без
//     RegisterCalls — пустые списки);
//   - подпакеты dto и converter — кадры протокола и мапперы.
//
// Изменения (сообщение, реакция, «прочитано») клиент делает через REST, по
// WebSocket шлёт только эфемерное: typing, команды и сигналы звонка, чат
// звонка. Кому рассылать события звонков, решает usecase call.Signaling;
// хаб только переводит их в кадры (converter.Events) и ставит в очереди.
package ws
