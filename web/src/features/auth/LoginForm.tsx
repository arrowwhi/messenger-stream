import { useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { isApiError } from '@/api'
import { useSessionStore } from '@/entities/session'
import { Button, TextField } from '@/shared/ui'
import styles from './AuthForm.module.css'
import { FormAlert, RateLimitAlert } from './FormAlert'
import { AUTH_TEXT, DEFAULT_RETRY_AFTER, fieldMessage } from './messages'
import { useCountdown } from './useCountdown'
import { validateLoginForm, type FieldErrorMap, type LoginField } from './validation'

type LoginAlert = 'credentials' | 'rateLimited' | 'network' | 'failed'

const LOGIN_ALERT_TEXT: Record<LoginAlert, string> = {
  credentials: AUTH_TEXT.invalidCredentials,
  rateLimited: AUTH_TEXT.rateLimitedNow,
  network: AUTH_TEXT.network,
  failed: AUTH_TEXT.loginFailed,
}

/**
 * Форма входа (DESIGN A1). После успеха никуда не переходит сама: сессия становится
 * `authenticated`, и страж маршрутов уводит на `next` или в /chats.
 */
export function LoginForm() {
  const [values, setValues] = useState({ login: '', password: '' })
  const [errors, setErrors] = useState<FieldErrorMap<LoginField>>({})
  const [alert, setAlert] = useState<LoginAlert | null>(null)
  const [pending, setPending] = useState(false)
  const [retryTotal, setRetryTotal] = useState(0)
  // Защита от повторной отправки: состояние обновится только при следующей отрисовке.
  const pendingRef = useRef(false)
  const loginRef = useRef<HTMLInputElement>(null)
  const passwordRef = useRef<HTMLInputElement>(null)
  const { secondsLeft, start: startCountdown } = useCountdown()
  const locked = secondsLeft > 0

  const handleChange = (field: LoginField) => (event: ChangeEvent<HTMLInputElement>) => {
    const { value } = event.target
    setValues((prev) => ({ ...prev, [field]: value }))
    setErrors((prev) => (prev[field] ? { ...prev, [field]: undefined } : prev))
    if (alert === 'credentials') setAlert(null)
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (pendingRef.current || locked) return

    const found = validateLoginForm(values)
    setErrors(found)
    if (found.login) return loginRef.current?.focus()
    if (found.password) return passwordRef.current?.focus()

    setAlert(null)
    pendingRef.current = true
    setPending(true)
    try {
      await useSessionStore.getState().login({
        login: values.login.trim(),
        password: values.password,
      })
    } catch (e) {
      if (isApiError(e, 'invalid_credentials')) {
        setAlert('credentials')
        passwordRef.current?.focus()
        passwordRef.current?.select()
      } else if (isApiError(e, 'rate_limited')) {
        const seconds = Math.ceil(e.retryAfter ?? DEFAULT_RETRY_AFTER)
        if (seconds > 0) {
          setRetryTotal(seconds)
          startCountdown(seconds)
        } else {
          // Паузы нет — отсчитывать нечего, но сказать о лимите нужно.
          setAlert('rateLimited')
        }
      } else if (isApiError(e, 'network')) {
        setAlert('network')
      } else {
        setAlert('failed')
      }
    } finally {
      pendingRef.current = false
      setPending(false)
    }
  }

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      <TextField
        ref={loginRef}
        label="Логин"
        name="login"
        size="l"
        autoComplete="username"
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        autoFocus
        value={values.login}
        onChange={handleChange('login')}
        error={errors.login && fieldMessage('login', errors.login)}
      />
      <TextField
        ref={passwordRef}
        label="Пароль"
        name="password"
        type="password"
        size="l"
        autoComplete="current-password"
        passwordToggle
        value={values.password}
        onChange={handleChange('password')}
        error={errors.password && fieldMessage('password', errors.password)}
      />
      {locked ? (
        <RateLimitAlert secondsLeft={secondsLeft} total={retryTotal} />
      ) : (
        alert && (
          <FormAlert icon={alert === 'network' ? 'offline' : 'warning'}>
            {LOGIN_ALERT_TEXT[alert]}
          </FormAlert>
        )
      )}
      <Button
        type="submit"
        size="l"
        fullWidth
        loading={pending}
        disabled={locked}
        className={styles.submit}
      >
        Войти
      </Button>
    </form>
  )
}
