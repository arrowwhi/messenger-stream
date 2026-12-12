// Экраны звонка. CallPage в слот callStage каркаса подключит задача сборки звонка (Ф11).
// GuestCallPage уже стоит на /g/:token: после входа гостя его показывает pages/guest
// внутри CallProvider с контроллером гостя (features/guest, точка подстановки — controller.ts).
// Участнику каркас ставит ещё CallHost (widgets/call) внутри CallProvider — один раз
// на всё время звонка: тосты и сброс состояния интерфейса.
export { CallPage, type CallPageProps } from './CallPage'
export { GuestCallPage } from './GuestCallPage'
