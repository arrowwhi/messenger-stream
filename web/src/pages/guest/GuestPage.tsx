import { useParams } from 'react-router'
import { useGuestFlow, type GuestFlowDeps } from '@/features/guest'
import { CallEnded } from '@/widgets/call'
import { Button, Logo, Spinner } from '@/shared/ui'
import { GuestCall } from './GuestCall'
import { GuestEntry } from './GuestEntry'
import { GuestError } from './GuestError'
import styles from './GuestPage.module.css'

/**
 * Гость по ссылке /g/:token (DESIGN.md F2–F6): проверка ссылки, вход с именем, проверка
 * микрофона (MicGate), звонок на всю ширину, итог. Маршрут есть только при включённых
 * звонках (shared/config/features.ts).
 */
export function GuestPage() {
  const { token = '' } = useParams()
  // Другая ссылка — другая модель: сессии гостя привязаны к токену ссылки.
  return <GuestFlowView key={token} token={token} />
}

export interface GuestFlowViewProps {
  token: string
  /** Зависимости модели (для тестов); по умолчанию — REST, `@/ws`, sessionStorage. */
  deps?: () => GuestFlowDeps
}

export function GuestFlowView({ token, deps }: GuestFlowViewProps) {
  const { flow, state } = useGuestFlow(token, deps)

  switch (state.kind) {
    case 'checking':
      return <Waiting label="Проверяем ссылку" />
    case 'connecting':
      // Связи нет, клиент переподключается: ждём (до таймаута модели), но даём уйти.
      return state.lost ? (
        <Waiting label="Нет связи, пробуем снова" onBack={() => flow.back()} />
      ) : (
        <Waiting label="Подключаемся к звонку" />
      )
    case 'entry':
      return (
        <div className={styles.entry}>
          <GuestEntry state={state} onSubmit={(name) => flow.submit(name)} />
        </div>
      )
    case 'call':
      return <GuestCall controller={state.controller} />
    case 'ended':
      return (
        <div className={styles.page}>
          <CallEnded
            reason={state.reason}
            guest
            action={
              <Button variant="secondary" iconLeft="refresh" onClick={() => flow.check()}>
                Проверить ссылку ещё раз
              </Button>
            }
          />
        </div>
      )
    case 'error':
      return (
        <div className={styles.page}>
          <GuestError
            state={state}
            onRetry={() => flow.retry()}
            onRestart={flow.hasSession() ? () => flow.back() : undefined}
          />
        </div>
      )
  }
}

function Waiting({ label, onBack }: { label: string; onBack?: () => void }) {
  return (
    <div className={styles.page} aria-busy="true">
      <div className={styles.waiting}>
        <Logo size="l" />
        <Spinner size={32} label={label} className={styles.spinner} />
        <p className={styles.waitingText}>{label}…</p>
        {onBack && (
          <Button variant="secondary" iconLeft="arrowLeft" onClick={onBack}>
            Назад
          </Button>
        )}
      </div>
    </div>
  )
}
