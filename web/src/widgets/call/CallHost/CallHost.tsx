import { useCallToasts } from '../lib/useCallToasts'
import { useResetUiOnNewCall } from '../lib/useResetUiOnNewCall'

/**
 * Невидимый хост звонка: тосты разовых событий и итога, сброс состояния интерфейса при
 * новом входе. Ставится один раз на уровне каркаса (внутри CallProvider) и живёт всё
 * время звонка: страница звонка перемонтируется при переходе между слотами каркаса
 * (свёрнут/развёрнут), и событие в этот момент потерялось бы.
 */
export function CallHost() {
  useCallToasts()
  useResetUiOnNewCall()
  return null
}
