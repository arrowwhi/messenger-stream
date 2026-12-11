import { useState } from 'react'
import { useNavigate } from 'react-router'
import { api, type S } from '@/api'
import { upsertChat } from '@/features/chat-members/chatSync'
import { CreateInviteDialog, useCreateInvite } from '@/features/invites'
import {
  ActionRow,
  SEARCH_MAX,
  UserNavigateRow,
  UserSearchResults,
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
  return open ? <NewChat onClose={onClose} /> : null
}

function NewChat({ onClose }: { onClose: () => void }) {
  const navigate = useNavigate()
  const isMobile = useIsMobile()
  const [query, setQuery] = useState('')
  const [openingId, setOpeningId] = useState<number | null>(null)
  const [groupOpen, setGroupOpen] = useState(false)
  const search = useUserSearch(query, true)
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
      <Modal open onClose={onClose} title="Новый чат" width={480} mobile="page">
        <div className={styles.form}>
          <TextField
            aria-label="Поиск по имени или логину"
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
