import { useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { api, type S } from '@/api'
import { upsertChat } from '@/features/chat-members/chatSync'
import { CreateInviteDialog, useCreateInvite } from '@/features/invites'
import {
  ActionRow,
  SEARCH_MAX,
  UserNavigateRow,
  UserSearchResults,
  useFocusOnOpen,
  useUserSearch,
} from '@/features/user-picker'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Button, EmptyState, Modal, TextField, toast } from '@/shared/ui'
import { CreateGroupDialog } from './CreateGroupDialog'
import { requestErrorText } from './groupTitle'
import styles from './NewChat.module.css'

export interface NewChatDialogProps {
  open: boolean
  onClose: () => void
}

/**
 * B12 «Новый чат»: поиск по имени и логину, первым пунктом — «Создать группу», затем
 * пользователи. Выбор открывает существующий или новый личный чат.
 * Десктоп — окно 480, мобильный — страница с «Назад».
 */
export function NewChatDialog({ open, onClose }: NewChatDialogProps) {
  const navigate = useNavigate()
  const isMobile = useIsMobile()
  const [query, setQuery] = useState('')
  const [openingId, setOpeningId] = useState<number | null>(null)
  const [groupOpen, setGroupOpen] = useState(false)
  // Окно всегда смонтировано (так Modal корректно открывается и закрывается); при
  // каждом открытии — с чистого листа
  const [wasOpen, setWasOpen] = useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) {
      setQuery('')
      setOpeningId(null)
      setGroupOpen(false)
    }
  }
  const search = useUserSearch(query, open)
  const searchRef = useRef<HTMLInputElement>(null)
  // На десктопе сразу печатаем; на телефоне клавиатура не выскакивает сама
  useFocusOnOpen(searchRef, open && !isMobile)
  const invite = useCreateInvite()

  const openDirect = async (user: S['User']) => {
    if (openingId !== null) return
    setOpeningId(user.id)
    try {
      // 200 — чат уже был, 201 — создан; повтор безопасен
      const chat = await api.chats.openDirect({ user_id: user.id })
      upsertChat(chat)
      onClose()
      navigate(`/chats/${chat.id}`)
    } catch (e) {
      setOpeningId(null)
      toast.show({ tone: 'error', text: requestErrorText(e, 'Не удалось открыть чат') })
    }
  }

  return (
    <>
      <Modal open={open} onClose={onClose} title="Новый чат" width={480} mobile="page">
        <div className={styles.form}>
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
          <UserSearchResults
            search={search}
            label="Пользователи"
            before={
              <div role="listitem">
                <ActionRow icon="users" label="Создать группу" onClick={() => setGroupOpen(true)} />
              </div>
            }
            renderRow={(user) => (
              <UserNavigateRow
                user={user}
                pending={openingId === user.id}
                disabled={openingId !== null && openingId !== user.id}
                onClick={() => void openDirect(user)}
              />
            )}
            empty={
              search.query ? (
                <EmptyState size="panel" icon="search" title="Никого не нашли" />
              ) : (
                <EmptyState
                  size="panel"
                  icon="userPlus"
                  title="Пока здесь только вы"
                  text="Пригласите друзей"
                  action={
                    <Button
                      iconLeft="link"
                      loading={invite.pending}
                      onClick={() => void invite.create()}
                    >
                      Создать приглашение
                    </Button>
                  }
                />
              )
            }
          />
        </div>
      </Modal>
      <CreateGroupDialog
        open={groupOpen}
        onClose={() => setGroupOpen(false)}
        onCreated={() => onClose()}
      />
      <CreateInviteDialog invite={invite.invite} onClose={invite.close} />
    </>
  )
}
