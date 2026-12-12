import {
  useCallActions,
  useCallSnapshot,
  type CallJoinTarget,
  type MicStatus,
} from '@/features/call/model'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Button, Icon, Modal, Spinner } from '@/shared/ui'
import styles from './MicGate.module.css'
import { useMountedOpen } from '../lib/useMountedOpen'

export interface MicGateProps {
  /** Куда входим: нужен для «Войти без микрофона». */
  target: CallJoinTarget
  /** Подпись кнопки отказа от входа: «Отмена» в чате, «Назад» у гостя (F2). */
  cancelLabel?: string
}

type GateStatus = Extract<MicStatus, 'pending' | 'denied' | 'missing'>

const TITLES: Record<GateStatus, string> = {
  pending: 'Разрешите доступ к микрофону',
  denied: 'Нет доступа к микрофону',
  missing: 'Микрофон не найден',
}

/**
 * Вход в звонок без микрофона (E8): ожидание системного запроса, отказ с шагами,
 * «микрофон не найден». Десктоп — окно 480, мобильный — полноэкранная страница.
 * Кнопки «Проверить ещё раз» и «Войти без микрофона» зовут действия синхронно.
 */
export function MicGate({ target, cancelLabel = 'Отмена' }: MicGateProps) {
  const phase = useCallSnapshot((s) => s.phase)
  const status = useCallSnapshot((s) => s.mic.status)
  const actions = useCallActions()
  const isMobile = useIsMobile()

  const open =
    phase === 'preparing' && (status === 'pending' || status === 'denied' || status === 'missing')
  const shown = useMountedOpen(open)
  const gate: GateStatus = status === 'denied' || status === 'missing' ? status : 'pending'
  const waiting = gate === 'pending'

  const cancel = () => actions.leave()
  const retry = () => actions.retryMicPermission()
  const listenOnly = () => actions.join(target, { withoutMic: true })

  const footer = waiting ? (
    <Button variant="secondary" onClick={cancel}>
      {cancelLabel}
    </Button>
  ) : isMobile ? (
    <Button variant="primary" onClick={retry}>
      Проверить ещё раз
    </Button>
  ) : (
    <>
      <Button variant="secondary" onClick={cancel}>
        {cancelLabel}
      </Button>
      <Button variant="primary" onClick={retry}>
        Проверить ещё раз
      </Button>
    </>
  )

  return (
    <Modal
      open={shown}
      onClose={cancel}
      title={TITLES[gate]}
      width={480}
      mobile="page"
      footer={footer}
    >
      <div className={styles.body} aria-live="polite">
        <span className={styles.icon} data-tone={waiting ? 'accent' : 'danger'}>
          <Icon name={waiting ? 'mic' : 'micOff'} size={24} />
        </span>
        {gate === 'pending' && (
          <>
            <p className={styles.text}>
              Браузер спросит разрешение на микрофон — нажмите «Разрешить». Без него вас не услышат.
            </p>
            <p className={styles.waiting}>
              <Spinner size={16} />
              Ждём ответа браузера…
            </p>
          </>
        )}
        {gate === 'denied' && (
          <>
            <p className={styles.text}>
              Браузер запретил доступ к микрофону. Чтобы говорить в звонке, разрешите его:
            </p>
            <ol className={styles.steps}>
              <li>
                <Icon name="lock" size={16} />
                1. Нажмите на значок замка в адресной строке
              </li>
              <li>
                <Icon name="mic" size={16} />
                2. Откройте «Микрофон»
              </li>
              <li>
                <Icon name="check" size={16} />
                3. Выберите «Разрешить»
              </li>
            </ol>
          </>
        )}
        {gate === 'missing' && (
          <p className={styles.text}>
            Подключите микрофон и проверьте ещё раз. Можно войти и без него — только слушать.
          </p>
        )}
        {!waiting && (
          <div className={styles.secondary}>
            <Button
              variant="text"
              fullWidth={isMobile}
              className={styles.wrapButton}
              onClick={listenOnly}
            >
              Войти без микрофона (только слушать)
            </Button>
            {isMobile && (
              <Button variant="text" fullWidth onClick={cancel}>
                {cancelLabel}
              </Button>
            )}
          </div>
        )}
      </div>
    </Modal>
  )
}
