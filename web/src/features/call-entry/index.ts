// Точка входа в звонок для лёгкой части приложения: мост к слою звонка (app/call) и
// буфер ранних входящих. Сам звонок (движок, адаптер, экраны) — отдельным чанком.
export { resetCallEntry, useCallEntry, type CallEntryState } from './store'
export { bufferedRinging, forgetRinging, startRingBuffer } from './ringBuffer'
