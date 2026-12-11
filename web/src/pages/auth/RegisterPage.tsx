import { AuthCard, EmptyState, TextLink } from '@/shared/ui'

/** Заглушка регистрации по приглашению /register/:invite (этап 1). */
export function RegisterPage() {
  return (
    <AuthCard
      title="Регистрация"
      footer={
        <>
          Уже есть аккаунт? <TextLink to="/login">Войти</TextLink>
        </>
      }
    >
      <EmptyState
        size="panel"
        icon="userPlus"
        title="Скоро"
        text="Регистрация по приглашению появится на этапе 1"
      />
    </AuthCard>
  )
}
