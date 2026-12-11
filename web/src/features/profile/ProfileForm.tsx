import {
  useCallback,
  useRef,
  useState,
  type ChangeEvent,
  type FormEvent,
  type KeyboardEvent,
} from 'react'
import { fieldErrors, isApiError, type Body, type S } from '@/api'
import { useSessionStore } from '@/entities/session'
import { userColorKey } from '@/entities/user'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Avatar, Button, TextField, toast } from '@/shared/ui'
import {
  fieldMessage,
  PROFILE_TEXT,
  validateEmail,
  validateName,
  type ProfileErrors,
  type ProfileField,
} from './validation'
import styles from './ProfileForm.module.css'

interface Values {
  name: string
  email: string
}

const FIELDS: readonly ProfileField[] = ['name', 'email']

function valuesOf(user: S['Me']): Values {
  return { name: user.name, email: user.email ?? '' }
}

/** Только изменённые поля (обрезанные); пустой email — удалить его. */
function changes(values: Values, user: S['Me']): Body<'updateMe'> {
  const body: Body<'updateMe'> = {}
  const name = values.name.trim()
  const email = values.email.trim()
  if (name !== user.name) body.name = name
  if (email !== (user.email ?? '')) body.email = email
  return body
}

/**
 * Профиль в настройках (DESIGN C1): аватар, имя, логин (только чтение), email.
 * Сохраняется кнопкой; уходят только изменённые поля. После успеха — тост «Сохранено»,
 * пользователь в сессии обновляется (имя и аватар везде).
 */
export function ProfileForm() {
  const user = useSessionStore((state) => state.user)
  if (!user) return null
  // key: после выхода и входа другим пользователем форма начинается заново.
  return <ProfileFormInner key={user.id} user={user} />
}

function ProfileFormInner({ user }: { user: S['Me'] }) {
  const isMobile = useIsMobile()
  const [values, setValues] = useState<Values>(() => valuesOf(user))
  const [serverErrors, setServerErrors] = useState<ProfileErrors>({})
  // Когда показывать клиентскую ошибку: имя — сразу после правки, email — после ухода
  // из поля (чтобы не ругать недописанный адрес) или попытки сохранить.
  const [shown, setShown] = useState<Partial<Record<ProfileField, boolean>>>({})
  // Пока идёт сохранение, поля только для чтения: ответ сервера перезапишет значения.
  const [pending, setPending] = useState(false)
  const pendingRef = useRef(false)
  const inputs = useRef<Partial<Record<ProfileField, HTMLInputElement | null>>>({})
  // Постоянные ref-функции: новая функция на каждой отрисовке переподключала бы ref.
  const nameRef = useCallback((node: HTMLInputElement | null) => {
    inputs.current.name = node
  }, [])
  const emailRef = useCallback((node: HTMLInputElement | null) => {
    inputs.current.email = node
  }, [])

  const clientErrors: ProfileErrors = {}
  const nameCode = validateName(values.name)
  const emailCode = validateEmail(values.email)
  if (nameCode) clientErrors.name = nameCode
  if (emailCode) clientErrors.email = emailCode

  const body = changes(values, user)
  const dirty = Object.keys(body).length > 0
  const valid = Object.keys(clientErrors).length === 0

  const errorOf = (field: ProfileField): string | undefined => {
    const code = serverErrors[field] ?? (shown[field] ? clientErrors[field] : undefined)
    return code && fieldMessage(field, code)
  }

  const handleChange = (field: ProfileField) => (event: ChangeEvent<HTMLInputElement>) => {
    const { value } = event.target
    setValues((prev) => ({ ...prev, [field]: value }))
    setServerErrors((prev) => (prev[field] ? { ...prev, [field]: undefined } : prev))
    if (field === 'name') setShown((prev) => (prev.name ? prev : { ...prev, name: true }))
  }

  const handleBlur = (field: ProfileField) => () => {
    setShown((prev) => (prev[field] ? prev : { ...prev, [field]: true }))
  }

  // Enter в поле при неактивной кнопке форму не отправит — покажем, что мешает.
  const handleKeyDown = (event: KeyboardEvent<HTMLFormElement>) => {
    if (event.key === 'Enter' && !valid) setShown({ name: true, email: true })
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (pendingRef.current) return
    if (!valid) {
      setShown({ name: true, email: true })
      const first = FIELDS.find((field) => clientErrors[field])
      if (first) inputs.current[first]?.focus()
      return
    }
    if (!dirty) return

    pendingRef.current = true
    setPending(true)
    // Прошлые ошибки сервера относятся к прошлой отправке.
    setServerErrors({})
    try {
      await useSessionStore.getState().updateProfile(body)
      const updated = useSessionStore.getState().user
      if (updated) setValues(valuesOf(updated))
      setShown({})
      toast.show({ tone: 'success', text: PROFILE_TEXT.saved })
    } catch (e) {
      // Сессия потеряна — уводит на вход страж маршрутов, тост не нужен.
      if (isApiError(e, 'unauthorized')) return

      const found: ProfileErrors = {}
      for (const [key, code] of Object.entries(fieldErrors(e))) {
        if ((key === 'name' || key === 'email') && code) found[key] = code
      }
      const first = FIELDS.find((field) => found[field])
      if (first) {
        setServerErrors(found)
        inputs.current[first]?.focus()
      } else {
        toast.show({ tone: 'error', text: PROFILE_TEXT.saveFailed })
      }
    } finally {
      pendingRef.current = false
      setPending(false)
    }
  }

  const size = isMobile ? 'l' : 'm'
  const preview = values.name.trim()

  return (
    <form className={styles.form} onSubmit={handleSubmit} onKeyDown={handleKeyDown} noValidate>
      <div className={styles.identity}>
        <Avatar name={preview} colorKey={userColorKey(user.id)} size={72} />
      </div>
      <TextField
        ref={nameRef}
        name="name"
        label="Имя"
        size={size}
        value={values.name}
        error={errorOf('name')}
        autoComplete="name"
        onChange={handleChange('name')}
        onBlur={handleBlur('name')}
        readOnly={pending}
      />
      <dl className={styles.readonly}>
        <dt className={styles.readonlyLabel}>Логин</dt>
        <dd className={styles.readonlyValue}>{user.login}</dd>
        <dd className={styles.readonlyHint}>Логин нельзя изменить</dd>
      </dl>
      <TextField
        ref={emailRef}
        name="email"
        type="email"
        label="Email (необязательно)"
        size={size}
        value={values.email}
        error={errorOf('email')}
        autoComplete="email"
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        onChange={handleChange('email')}
        onBlur={handleBlur('email')}
        readOnly={pending}
      />
      <div className={styles.actions}>
        <Button
          type="submit"
          size={size}
          fullWidth={isMobile}
          loading={pending}
          disabled={!pending && (!dirty || !valid)}
        >
          Сохранить
        </Button>
      </div>
    </form>
  )
}
