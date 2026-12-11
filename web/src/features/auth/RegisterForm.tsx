import { useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { fieldErrors, isApiError } from '@/api'
import { useSessionStore } from '@/entities/session'
import { Button, TextField } from '@/shared/ui'
import styles from './AuthForm.module.css'
import { FormAlert, RateLimitAlert } from './FormAlert'
import { AUTH_TEXT, DEFAULT_RETRY_AFTER, fieldMessage } from './messages'
import { useCountdown } from './useCountdown'
import {
  REGISTER_FIELDS,
  validatePasswordConfirm,
  validateRegisterField,
  validateRegisterForm,
  type FieldErrorMap,
  type RegisterField,
  type RegisterValues,
} from './validation'

export interface RegisterFormProps {
  /** Код из ссылки /register/:invite (формат уже проверен). */
  inviteCode: string
  inviterName: string
  /** Инвайт перестал действовать, пока заполняли форму (404 invite_invalid). */
  onInviteInvalid: () => void
}

/** Поля запроса регистрации, которые есть на форме (остальные ошибки — баннером). */
const SERVER_FIELDS: Record<string, RegisterField> = {
  name: 'name',
  login: 'login',
  password: 'password',
  email: 'email',
}

const EMPTY: RegisterValues = { name: '', login: '', password: '', passwordConfirm: '', email: '' }

/**
 * Форма регистрации по инвайту (DESIGN A2). Ошибки полей проверяются при уходе из поля
 * и при отправке, снимаются при правке. После успеха страж уводит в /chats.
 */
export function RegisterForm({ inviteCode, inviterName, onInviteInvalid }: RegisterFormProps) {
  const [values, setValues] = useState<RegisterValues>(EMPTY)
  const [errors, setErrors] = useState<FieldErrorMap<RegisterField>>({})
  const [alert, setAlert] = useState<string | null>(null)
  const [pending, setPending] = useState(false)
  const [retryTotal, setRetryTotal] = useState(0)
  const pendingRef = useRef(false)
  const { secondsLeft, start: startCountdown } = useCountdown()
  const locked = secondsLeft > 0
  // Поля, которые уже правили: пустое нетронутое поле при уходе из него не ругаем.
  const edited = useRef(new Set<RegisterField>())
  const inputs = useRef<Partial<Record<RegisterField, HTMLInputElement | null>>>({})
  // Постоянные ref-функции полей: новая функция на каждой отрисовке переподключала бы ref.
  const [inputRefs] = useState(
    () =>
      Object.fromEntries(
        REGISTER_FIELDS.map((name) => [
          name,
          (node: HTMLInputElement | null) => {
            inputs.current[name] = node
          },
        ]),
      ) as Record<RegisterField, (node: HTMLInputElement | null) => void>,
  )

  const focusFirst = (found: FieldErrorMap<RegisterField>) => {
    const first = REGISTER_FIELDS.find((field) => found[field])
    if (first) inputs.current[first]?.focus()
  }

  // «Повторите пароль» зависит от «Пароля»: его перепроверяем, если в нём уже что-то есть.
  const confirmTouched = () =>
    edited.current.has('passwordConfirm') && values.passwordConfirm !== ''

  const handleChange = (field: RegisterField) => (event: ChangeEvent<HTMLInputElement>) => {
    const { value } = event.target
    edited.current.add(field)
    setValues((prev) => ({ ...prev, [field]: value }))
    setErrors((prev) => {
      const next = prev[field] ? { ...prev, [field]: undefined } : prev
      // Пароль исправили так, что повтор совпал, — снимаем «Пароли не совпадают» сразу.
      // Новое несовпадение покажем при уходе из поля, а не на каждой букве.
      if (
        field === 'password' &&
        next.passwordConfirm &&
        confirmTouched() &&
        !validatePasswordConfirm(value, values.passwordConfirm)
      ) {
        return { ...next, passwordConfirm: undefined }
      }
      return next
    })
  }

  const handleBlur = (field: RegisterField) => () => {
    if (!edited.current.has(field)) return
    const code = validateRegisterField(field, values)
    const confirm =
      field === 'password' && confirmTouched()
        ? { passwordConfirm: validateRegisterField('passwordConfirm', values) ?? undefined }
        : {}
    setErrors((prev) => ({ ...prev, [field]: code ?? undefined, ...confirm }))
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (pendingRef.current || locked) return

    const found = validateRegisterForm(values)
    setErrors(found)
    if (Object.keys(found).length > 0) return focusFirst(found)

    setAlert(null)
    pendingRef.current = true
    setPending(true)
    try {
      const email = values.email.trim()
      await useSessionStore.getState().register({
        invite_code: inviteCode,
        name: values.name.trim(),
        login: values.login.trim(),
        password: values.password,
        email: email === '' ? null : email,
      })
    } catch (e) {
      if (isApiError(e, 'invite_invalid')) return onInviteInvalid()

      const server: FieldErrorMap<RegisterField> = {}
      for (const [key, code] of Object.entries(fieldErrors(e))) {
        const field = SERVER_FIELDS[key]
        if (field && code) server[field] = code
      }
      if (isApiError(e, 'login_taken') && !server.login) server.login = 'taken'

      if (Object.keys(server).length > 0) {
        setErrors(server)
        focusFirst(server)
      } else if (isApiError(e, 'network')) {
        setAlert(AUTH_TEXT.network)
      } else if (isApiError(e, 'rate_limited')) {
        const seconds = Math.ceil(e.retryAfter ?? DEFAULT_RETRY_AFTER)
        if (seconds > 0) {
          setRetryTotal(seconds)
          startCountdown(seconds)
        } else {
          setAlert(AUTH_TEXT.rateLimitedNow)
        }
      } else if (isApiError(e, 'validation_failed')) {
        setAlert(AUTH_TEXT.registerCheckFields)
      } else {
        setAlert(AUTH_TEXT.registerFailed)
      }
    } finally {
      pendingRef.current = false
      setPending(false)
    }
  }

  const field = (name: RegisterField) => ({
    ref: inputRefs[name],
    name,
    size: 'l' as const,
    value: values[name],
    onChange: handleChange(name),
    onBlur: handleBlur(name),
    error: errors[name] && fieldMessage(name, errors[name]),
  })

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      <p className={styles.lead}>
        Вас пригласил(а) <strong>{inviterName}</strong>
      </p>
      <TextField
        {...field('name')}
        label="Имя"
        hint="Как вас видят"
        autoComplete="name"
        autoFocus
      />
      <TextField
        {...field('login')}
        label="Логин"
        autoComplete="username"
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
      />
      <TextField
        {...field('password')}
        label="Пароль"
        type="password"
        autoComplete="new-password"
        passwordToggle
      />
      <TextField
        {...field('passwordConfirm')}
        label="Повторите пароль"
        type="password"
        autoComplete="new-password"
      />
      <TextField
        {...field('email')}
        label="Email (необязательно)"
        type="email"
        inputMode="email"
        autoComplete="email"
        autoCapitalize="none"
        spellCheck={false}
        hint="Пока не используется, пригодится для восстановления доступа"
      />
      {locked ? (
        <RateLimitAlert secondsLeft={secondsLeft} total={retryTotal} />
      ) : (
        alert && (
          <FormAlert icon={alert === AUTH_TEXT.network ? 'offline' : 'warning'}>{alert}</FormAlert>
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
        Создать аккаунт
      </Button>
    </form>
  )
}
