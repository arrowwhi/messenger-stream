import { useId, useState, type FormEvent } from 'react'
import { FormAlert } from '@/features/auth'
import { participantKey } from '@/features/call/model'
import {
  guestNameMessage,
  normalizeGuestName,
  validateGuestName,
  type GuestEntryAlert,
  type GuestFlowState,
} from '@/features/guest'
import { AuthCard, Avatar, Button, Icon, TextField } from '@/shared/ui'
import { formatRetryIn, listNames, placesText, useSecondsUntil } from './lib'
import styles from './GuestPage.module.css'

const ALERT_TEXT: Record<GuestEntryAlert, string> = {
  // 429 без паузы (retry_after: 0): отсчитывать нечего
  rate_limited: 'Слишком много попыток. Попробуйте ещё раз',
  network: 'Нет соединения с сервером. Проверьте интернет и попробуйте ещё раз',
  failed: 'Не удалось войти. Попробуйте ещё раз',
}

/** Сколько аватаров показать в стопке; остальные — «+N». */
const STACK_MAX = 4

export interface GuestEntryProps {
  state: Extract<GuestFlowState, { kind: 'entry' }>
  onSubmit: (name: string) => void
}

/**
 * Вход гостя (DESIGN.md F2): группа, кто в звонке, сколько мест, поле «Ваше имя» с
 * предупреждением про IP-адрес, «Войти в звонок». Пустое имя — кнопка неактивна.
 */
export function GuestEntry({ state, onSubmit }: GuestEntryProps) {
  const { preview, submitting, nameError, alert } = state
  const [name, setName] = useState(state.name)
  const noteId = useId()
  // Ошибку сервера (422) показываем, пока имя не поменяли.
  const [serverErrorFor, setServerErrorFor] = useState<string | null>(null)
  const secondsLeft = useSecondsUntil(state.retryAt)
  const locked = secondsLeft > 0

  const normalized = normalizeGuestName(name)
  // Длинное имя подсвечиваем сразу; пустое — кнопка просто неактивна.
  const liveError = normalized === '' ? null : validateGuestName(normalized)
  const shownError =
    liveError ??
    (nameError && (serverErrorFor === null || serverErrorFor === name) ? nameError : null)

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting || locked || normalized === '' || liveError) return
    setServerErrorFor(name)
    onSubmit(name)
  }

  const names = preview.participants.map((p) => p.name)
  const free = Math.max(0, preview.capacity - preview.count)

  return (
    <AuthCard title="Вас приглашают в звонок">
      <section className={styles.call} aria-label="Звонок">
        <p className={styles.callTitle}>{preview.chat_title}</p>
        {preview.participants.length > 0 && (
          <div className={styles.stack} aria-hidden="true">
            {preview.participants.slice(0, STACK_MAX).map((p) => (
              <Avatar
                key={p.peer_id}
                name={p.name}
                colorKey={participantKey({ userId: p.user_id, peerId: p.peer_id })}
                size={40}
                className={styles.stackAvatar}
              />
            ))}
            {preview.participants.length > STACK_MAX && (
              <span className={styles.stackMore}>+{preview.participants.length - STACK_MAX}</span>
            )}
          </div>
        )}
        <p className={styles.callMeta}>
          Сейчас в звонке: {preview.count}
          {names.length > 0 && <span className={styles.callNames}>{listNames(names)}</span>}
        </p>
        <p className={styles.callPlaces}>
          Свободно {placesText(free)} из {preview.capacity}
        </p>
      </section>

      <form className={styles.form} onSubmit={handleSubmit} noValidate>
        <TextField
          label="Ваше имя"
          name="name"
          size="l"
          autoComplete="nickname"
          autoFocus
          enterKeyHint="go"
          value={name}
          onChange={(event) => setName(event.target.value)}
          error={shownError ? guestNameMessage(shownError) : undefined}
          aria-describedby={noteId}
        />
        {/* Риск из PLAN.md: в mesh участники видят IP-адрес друг друга — предупреждаем до входа */}
        <p id={noteId} className={styles.note}>
          <Icon name="info" size={16} className={styles.noteIcon} />
          Участники увидят ваше имя и IP-адрес
        </p>
        {locked ? (
          <FormAlert>Слишком много попыток. Попробуйте {formatRetryIn(secondsLeft)}</FormAlert>
        ) : (
          alert && (
            <FormAlert icon={alert === 'network' ? 'offline' : 'warning'}>
              {ALERT_TEXT[alert]}
            </FormAlert>
          )
        )}
        <Button
          type="submit"
          size="l"
          fullWidth
          iconLeft="phone"
          loading={submitting}
          disabled={locked || normalized === '' || liveError !== null}
          className={styles.submit}
        >
          Войти в звонок
        </Button>
      </form>
    </AuthCard>
  )
}
