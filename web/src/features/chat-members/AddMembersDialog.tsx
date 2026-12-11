import { useRef, useState } from 'react'
import { api, fieldErrors, isApiError, type S } from '@/api'
import { requestErrorText } from '@/features/new-chat/groupTitle'
import {
  SEARCH_MAX,
  UserSearchResults,
  UserSelectRow,
  useFocusOnOpen,
  useUserSearch,
} from '@/features/user-picker'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Button, EmptyState, Modal, TextField, toast } from '@/shared/ui'
import { setMembers } from './membersStore'
import styles from './ChatMembers.module.css'

export interface AddMembersDialogProps {
  open: boolean
  onClose: () => void
  chatId: number
  /** Кто уже в группе — их в списке нет. */
  memberIds: ReadonlySet<number>
  /** Добавлены: полный список участников после добавления. */
  onAdded: (members: S['Member'][]) => void
}

/** B16 «Добавление участников»: как «Новый чат», но выбор чекбоксами и только не-участники. */
export function AddMembersDialog({
  open,
  onClose,
  chatId,
  memberIds,
  onAdded,
}: AddMembersDialogProps) {
  const isMobile = useIsMobile()
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState<number[]>([])
  const [error, setError] = useState<string>()
  const [submitting, setSubmitting] = useState(false)
  // Окно всегда смонтировано; при каждом открытии — с чистого листа
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) {
      setQuery('')
      setSelected([])
      setError(undefined)
      setSubmitting(false)
    }
  }
  const search = useUserSearch(query, open)
  const searchRef = useRef<HTMLInputElement>(null)
  // На десктопе сразу печатаем; на телефоне клавиатура не выскакивает сама
  useFocusOnOpen(searchRef, open && !isMobile)
  const count = selected.length

  const toggle = (id: number, checked: boolean) => {
    setError(undefined)
    setSelected((prev) =>
      checked ? [...prev.filter((x) => x !== id), id] : prev.filter((x) => x !== id),
    )
  }

  const submit = async () => {
    if (count === 0 || submitting) return
    setSubmitting(true)
    try {
      const page = await api.members.add(chatId, { user_ids: selected })
      setMembers(chatId, page.items)
      onAdded(page.items)
      toast.show({
        tone: 'success',
        text: count === 1 ? 'Участник добавлен' : 'Участники добавлены',
      })
      onClose()
    } catch (e) {
      setSubmitting(false)
      const code = fieldErrors(e).user_ids
      if (isApiError(e, 'validation_failed') && code) {
        setError(
          code === 'not_found'
            ? 'Кого-то из выбранных уже нет. Обновите список и выберите снова'
            : 'Проверьте выбранных участников',
        )
        return
      }
      toast.show({ tone: 'error', text: requestErrorText(e, 'Не удалось добавить участников') })
    }
  }

  const label = count > 0 ? `Добавить (${count})` : 'Добавить'
  const addButton = (
    <Button
      size={isMobile ? 's' : 'm'}
      variant={isMobile ? 'text' : 'primary'}
      disabled={count === 0}
      loading={submitting}
      onClick={() => void submit()}
    >
      {label}
    </Button>
  )

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Добавить участников"
      width={480}
      mobile="page"
      headerAction={isMobile ? addButton : undefined}
      footer={
        isMobile ? undefined : (
          <>
            <Button variant="secondary" onClick={onClose}>
              Отмена
            </Button>
            {addButton}
          </>
        )
      }
    >
      <div className={styles.dialogBody}>
        <TextField
          aria-label="Поиск по имени или логину"
          ref={searchRef}
          placeholder="Поиск"
          iconLeft="search"
          clearable
          size={isMobile ? 'l' : 'm'}
          maxLength={SEARCH_MAX}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <p className={styles.hint}>Новые участники увидят всю историю</p>
        {error && (
          <p className={styles.fieldError} role="alert">
            {error}
          </p>
        )}
        <UserSearchResults
          search={search}
          label="Пользователи"
          filter={(user) => !memberIds.has(user.id)}
          renderRow={(user) => (
            <UserSelectRow
              user={user}
              checked={selected.includes(user.id)}
              onChange={(checked) => toggle(user.id, checked)}
            />
          )}
          empty={
            search.query ? (
              <EmptyState size="panel" icon="search" title="Никого не нашли" />
            ) : (
              <EmptyState size="panel" icon="users" title="Все уже здесь" />
            )
          }
        />
      </div>
    </Modal>
  )
}
