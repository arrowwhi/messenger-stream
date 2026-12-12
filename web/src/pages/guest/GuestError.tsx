import type { GuestErrorKind, GuestFlowState } from '@/features/guest'
import { Button, PageError } from '@/shared/ui'
import { formatRetryIn, useSecondsUntil } from './lib'

interface ErrorText {
  title: string
  text: string
  /** Подпись кнопки повтора; null — повторять нечего. */
  action: string | null
}

const TEXTS: Record<Exclude<GuestErrorKind, 'rate_limited'>, ErrorText> = {
  // Отозванная ссылка и закончившийся звонок для сервера неразличимы (404 guest_link_invalid).
  invalid: {
    title: 'Ссылка не работает',
    text: 'Звонок уже закончился, ссылку отозвали или в ней опечатка. Попросите новую',
    action: null,
  },
  room_full: {
    title: 'Комната заполнена',
    text: 'В звонке уже 5 человек. Попробуйте позже',
    action: 'Попробовать снова',
  },
  network: {
    title: 'Нет соединения с сервером',
    text: 'Проверьте интернет и попробуйте ещё раз',
    action: 'Повторить',
  },
  failed: {
    title: 'Не удалось открыть звонок',
    text: 'Что-то пошло не так. Попробуйте ещё раз',
    action: 'Повторить',
  },
  replaced: {
    title: 'Звонок открыт в другой вкладке',
    text: 'Вы вошли по этой ссылке в другой вкладке, поэтому здесь звонок закрыт',
    action: 'Вернуться в звонок здесь',
  },
}

export interface GuestErrorProps {
  state: Extract<GuestFlowState, { kind: 'error' }>
  onRetry: () => void
  /**
   * «Войти заново»: забыть сессию во вкладке и вернуться к форме. Есть, только если сессия
   * сохранена — иначе «Повторить» и так ведёт к ссылке; показывается при сбое и нет сети,
   * чтобы из повторяющейся ошибки был выход.
   */
  onRestart?: () => void
}

/** Ссылка недействительна, комната полна, лимит попыток, нет сети (DESIGN.md F3). */
export function GuestError({ state, onRetry, onRestart }: GuestErrorProps) {
  const secondsLeft = useSecondsUntil(state.retryAt)

  if (state.error === 'rate_limited') {
    const locked = secondsLeft > 0
    return (
      <PageError
        title="Слишком много попыток"
        text={locked ? `Попробуйте ${formatRetryIn(secondsLeft)}` : 'Попробуйте ещё раз'}
        action={
          <Button size="l" iconLeft="refresh" disabled={locked} onClick={onRetry}>
            Повторить
          </Button>
        }
      />
    )
  }

  const { title, text, action } = TEXTS[state.error]
  const restart = onRestart && (state.error === 'failed' || state.error === 'network')
  return (
    <PageError
      title={title}
      text={text}
      action={
        action && (
          <>
            <Button size="l" iconLeft="refresh" onClick={onRetry}>
              {action}
            </Button>
            {restart && (
              <Button size="l" variant="secondary" onClick={onRestart}>
                Войти заново
              </Button>
            )}
          </>
        )
      }
    />
  )
}
