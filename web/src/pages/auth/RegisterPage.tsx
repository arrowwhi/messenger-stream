import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { api, isAborted, isApiError } from '@/api'
import { isInviteCodeFormat, RegisterForm } from '@/features/auth'
import { AuthCard, Button, PageError, Skeleton, TextLink } from '@/shared/ui'
import styles from './RegisterPage.module.css'

type InviteState =
  | { status: 'loading' }
  | { status: 'ready'; inviterName: string }
  | { status: 'invalid' }
  | { status: 'error'; network: boolean }

/** Регистрация по инвайту /register/:invite (DESIGN A2, A3). */
export function RegisterPage() {
  const { invite } = useParams()
  if (!isInviteCodeFormat(invite)) return <InviteInvalid />
  // key: другой код в адресе — проверка с нуля.
  return <RegisterByInvite key={invite} code={invite} />
}

function RegisterByInvite({ code }: { code: string }) {
  const [state, setState] = useState<InviteState>({ status: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    api.invites
      .preview(code, { signal: controller.signal })
      .then((preview) => setState({ status: 'ready', inviterName: preview.inviter_name }))
      .catch((e: unknown) => {
        if (isAborted(e)) return
        if (isApiError(e, 'invite_invalid')) setState({ status: 'invalid' })
        else setState({ status: 'error', network: isApiError(e, 'network') })
      })
    return () => controller.abort()
  }, [code, attempt])

  if (state.status === 'invalid') return <InviteInvalid />

  if (state.status === 'error') {
    return (
      <PageError
        title="Не удалось проверить приглашение"
        text={
          state.network
            ? 'Нет соединения с сервером. Проверьте интернет и попробуйте ещё раз'
            : 'Не удалось проверить приглашение. Попробуйте ещё раз'
        }
        action={
          <Button
            size="l"
            iconLeft="refresh"
            onClick={() => {
              setState({ status: 'loading' })
              setAttempt((n) => n + 1)
            }}
          >
            Повторить
          </Button>
        }
      />
    )
  }

  return (
    <AuthCard
      title="Регистрация"
      footer={
        <>
          Уже есть аккаунт? <TextLink to="/login">Войти</TextLink>
        </>
      }
    >
      {state.status === 'loading' ? (
        <div className={styles.skeleton} aria-busy="true">
          <span className="visually-hidden" role="status">
            Проверяем приглашение
          </span>
          <Skeleton width="60%" className={styles.lead} />
          {[0, 1, 2, 3, 4].map((i) => (
            <div key={i} className={styles.field}>
              <Skeleton width="35%" />
              <Skeleton className={styles.control} />
            </div>
          ))}
          <Skeleton className={styles.control} />
        </div>
      ) : (
        <RegisterForm
          inviteCode={code}
          inviterName={state.inviterName}
          onInviteInvalid={() => setState({ status: 'invalid' })}
        />
      )}
    </AuthCard>
  )
}

/** A3: инвайт использован, отозван, не существует или код не по формату. */
function InviteInvalid() {
  const navigate = useNavigate()
  return (
    <PageError
      title="Приглашение недействительно"
      text="Ссылка уже использована или отозвана. Попросите новую у того, кто вас пригласил"
      action={
        <Button size="l" onClick={() => navigate('/login')}>
          Войти
        </Button>
      }
    />
  )
}
