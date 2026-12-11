// Экраны звонка. Маршрутов пока нет: подключит задача сборки звонка (Ф11) —
// CallPage в слот callStage каркаса, GuestCallPage на /g/:token после входа гостя.
// Участнику каркас ставит ещё CallHost (widgets/call) внутри CallProvider — один раз
// на всё время звонка: тосты и сброс состояния интерфейса.
export { CallPage, type CallPageProps } from './CallPage'
export { GuestCallPage } from './GuestCallPage'
