// Экраны звонка. Маршрутов нет: CallPage ставит в слот callStage каркаса слой звонка
// (app/call/CallLayer.tsx, Ф11) вместе с CallHost (widgets/call) внутри CallProvider —
// один раз на всё время сессии: тосты и сброс состояния интерфейса. GuestCallPage на
// /g/:token после входа гостя подключает задача гостя (Ф10).
export { CallDialogs, CallPage, type CallPageProps } from './CallPage'
export { GuestCallPage } from './GuestCallPage'
