import { useId, useRef, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { api, fieldErrors, isApiError, type S } from '@/api'
import { upsertChat } from '@/features/chat-members/chatSync'
import {
  SEARCH_MAX,
  UserSearchResults,
  UserSelectRow,
  useFocusOnOpen,
  useUserSearch,
} from '@/features/user-picker'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Button, EmptyState, Icon, Modal, TextField, toast } from '@/shared/ui'
import {
  checkGroupTitle,
  groupFieldErrors,
  groupTitleMessage,
  normalizeGroupTitle,
  requestErrorText,
} from './groupTitle'
import styles from './NewChat.module.css'

export interface CreateGroupDialogProps {
  open: boolean
  onClose: () => void
  /** Группа создана и открыта (например, чтобы закрыть окно «Новый чат» под этим). */
  onCreated?: (chat: S['Chat']) => void
}

/**
 * B13 «Создание группы»: название, поиск, выбор участников чекбоксами, чипы выбранных.
 * Десктоп — окно 480, мобильный — страница с «Создать» в шапке.
 */
export function CreateGroupDialog({ open, onClose, onCreated }: CreateGroupDialogProps) {
  const navigate = useNavigate()
  const isMobile = useIsMobile()
  const [title, setTitle] = useState('')
  const [titleError, setTitleError] = useState<string>()
  const [membersError, setMembersError] = useState<string>()
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState<S['User'][]>([])
  const [submitting, setSubmitting] = useState(false)
  // Окно всегда смонтировано; при каждом открытии — с чистого листа
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) {
      setTitle('')
      setTitleError(undefined)
      setMembersError(undefined)
      setQuery('')
      setSelected([])
      setSubmitting(false)
    }
  }
  const search = useUserSearch(query, open)
  const titleRef = useRef<HTMLInputElement>(null)
  // На десктопе сразу печатаем; на телефоне клавиатура не выскакивает сама
  useFocusOnOpen(titleRef, open && !isMobile)
  const formId = `create-group-${useId().replace(/:/g, '')}`

  const selectedIds = new Set(selected.map((u) => u.id))
  const canSubmit = normalizeGroupTitle(title) !== ''

  const toggle = (user: S['User'], checked: boolean) => {
    setMembersError(undefined)
    setSelected((prev) =>
      checked
        ? [...prev.filter((u) => u.id !== user.id), user]
        : prev.filter((u) => u.id !== user.id),
    )
  }

  const submit = async (event?: FormEvent) => {
    event?.preventDefault()
    if (submitting) return
    const code = checkGroupTitle(title)
    if (code) {
      setTitleError(groupTitleMessage(code))
      return
    }
    setSubmitting(true)
    try {
      const chat = await api.chats.createGroup({
        title: normalizeGroupTitle(title),
        member_ids: selected.map((u) => u.id),
      })
      upsertChat(chat)
      onCreated?.(chat)
      onClose()
      navigate(`/chats/${chat.id}`)
    } catch (e) {
      setSubmitting(false)
      const fields = groupFieldErrors(fieldErrors(e))
      if (isApiError(e, 'validation_failed') && (fields.title || fields.members)) {
        setTitleError(fields.title)
        setMembersError(fields.members)
        return
      }
      toast.show({ tone: 'error', text: requestErrorText(e, 'Не удалось создать группу') })
    }
  }

  const createButton = (
    <Button
      type="submit"
      form={formId}
      size={isMobile ? 's' : 'm'}
      variant={isMobile ? 'text' : 'primary'}
      disabled={!canSubmit}
      loading={submitting}
    >
      Создать
    </Button>
  )

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Создание группы"
      width={480}
      mobile="page"
      headerAction={isMobile ? createButton : undefined}
      footer={
        isMobile ? undefined : (
          <>
            <Button variant="secondary" onClick={onClose}>
              Отмена
            </Button>
            {createButton}
          </>
        )
      }
    >
      <form id={formId} className={styles.form} onSubmit={(e) => void submit(e)} noValidate>
        <TextField
          label="Название группы"
          ref={titleRef}
          size={isMobile ? 'l' : 'm'}
          value={title}
          error={titleError}
          autoComplete="off"
          onChange={(e) => {
            setTitle(e.target.value)
            setTitleError(undefined)
          }}
        />
        <TextField
          aria-label="Поиск по имени или логину"
          placeholder="Поиск"
          iconLeft="search"
          clearable
          size={isMobile ? 'l' : 'm'}
          maxLength={SEARCH_MAX}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          // Enter в поиске не должен создавать группу
          onKeyDown={(e) => {
            if (e.key === 'Enter') e.preventDefault()
          }}
        />
        {selected.length > 0 && (
          <ul className={styles.chips} aria-label="Выбранные участники">
            {selected.map((user) => (
              <li key={user.id}>
                <button
                  type="button"
                  className={styles.chip}
                  aria-label={`Убрать ${user.name}`}
                  onClick={() => toggle(user, false)}
                >
                  <span className={styles.chipName}>{user.name}</span>
                  <Icon name="close" size={16} />
                </button>
              </li>
            ))}
          </ul>
        )}
        <p className={styles.counter} aria-live="polite">
          Выбрано: {selected.length}
        </p>
        {membersError && (
          <p className={styles.fieldError} role="alert">
            {membersError}
          </p>
        )}
        <UserSearchResults
          search={search}
          label="Пользователи"
          renderRow={(user) => (
            <UserSelectRow
              user={user}
              checked={selectedIds.has(user.id)}
              onChange={(checked) => toggle(user, checked)}
            />
          )}
          empty={
            search.query ? (
              <EmptyState size="panel" icon="search" title="Никого не нашли" />
            ) : (
              <EmptyState
                size="panel"
                icon="users"
                title="Пока здесь только вы"
                text="Группу можно создать и без участников, а добавить их позже"
              />
            )
          }
        />
      </form>
    </Modal>
  )
}
