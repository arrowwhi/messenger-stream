// Package ws — WebSocket-транспорт на адресах /ws (пользователь, сессия из
// cookie) и /ws/guest (гость, первым кадром guest.auth); библиотека
// coder/websocket. Протокол — api/PROTOCOL.md, обзор и лимиты —
// docs/ARCHITECTURE.md (§6).
//
// Состав:
//   - hub.go — Hub: реестр «пользователь → соединения» и «место гостя →
//     соединение» в памяти, лимиты подключений, рассылка событий
//     (реализует realtime.Publisher), CloseConn/CloseSession, остановка;
//   - serve.go — приём соединений: сессия или guest.auth, апгрейд, ready,
//     цикл чтения;
//   - conn.go — соединение: ограниченная очередь исходящих, один писатель,
//     закрытие с коротким рукопожатием и принудительным разрывом;
//   - command.go — конверт команд, маршрутизация по типу, ack/error,
//     DecodePayload, встроенный ping;
//   - typing.go — команда typing → chat.typing участникам чата;
//   - limiter.go — token bucket частоты кадров и счётчик отказов;
//   - ports.go — порты хаба (Authenticator, GuestAuthenticator, ReadyProvider,
//     MemberStore) и заглушки гостей и ready до этапов звонков;
//   - подпакеты dto и converter — кадры протокола и мапперы.
//
// Изменения (сообщение, реакция, «прочитано») клиент делает через REST, по
// WebSocket шлёт только эфемерное: typing, команды и сигналы звонка, чат
// звонка. Обработчики команд звонков регистрируют следующие этапы через
// Hub.Handle.
package ws
