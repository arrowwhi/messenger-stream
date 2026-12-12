import { useCallback, useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { api, fieldErrors, isAborted, isApiError, type S } from '@/api'
import { chatColorKey } from '@/entities/chat'
import { useSessionStore } from '@/entities/session'
import {
  checkGroupTitle,
  groupTitleMessage,
  normalizeGroupTitle,
  requestErrorText,
} from '@/features/new-chat/groupTitle'
import { UserRowSkeleton, UserStaticRow, type UserStaticRowProps } from '@/features/user-picker'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { usePresence } from '@/shared/realtime'
import {
  Avatar,
  Button,
  ConfirmDialog,
  EmptyState,
  IconButton,
  Menu,
  PageError,
  Skeleton,
  Tag,
  TextField,
  toast,
} from '@/shared/ui'
import { AddMembersDialog } from './AddMembersDialog'
import {
  getCachedChat,
  onChatRemoved,
  onChatUpdated,
  onRecovered,
  removeChat,
  upsertChat,
} from './chatSync'
import { forgetMembers, loadMembers, removeMemberOptimistic, useChatMembers } from './membersStore'
import { membersCountText } from './plural'
import { chatRemovedText, GROUP_DELETED_TEXT } from './removedText'
import styles from './ChatMembers.module.css'

type Chat = S['Chat']
type Member = S['Member']

type Confirm =
  | { kind: 'remove'; user: S['User'] }
  | { kind: 'transfer'; user: S['User'] }
  | { kind: 'leave' }
  // Владелец — единственный участник: выход удаляет группу вместе с перепиской
  | { kind: 'delete' }

function isUnavailable(e: unknown): boolean {
  return isApiError(e, 'not_found') || isApiError(e, 'forbidden')
}

function loadErrorText(e: unknown): string {
  return isApiError(e, 'network')
    ? 'Нет соединения с сервером. Проверьте интернет и попробуйте ещё раз'
    : 'Попробуйте ещё раз'
}

/**
 * Сведения о чате (правая панель /chats/:id/info). Личный — аватар, имя, логин.
 * Группа — название, участники и управление: у создателя (B14) переименование,
 * добавление, удаление и передача группы; у участника (B15) — «Покинуть группу».
 */
export function ChatDetails({ chatId }: { chatId: number }) {
  const navigate = useNavigate()
  const me = useSessionStore((s) => s.user)
  const [chat, setChat] = useState<Chat | undefined>(() => getCachedChat(chatId))
  const [status, setStatus] = useState<'loading' | 'ready' | 'error'>(() =>
    getCachedChat(chatId) ? 'ready' : 'loading',
  )
  const [error, setError] = useState<unknown>(null)
  const [attempt, setAttempt] = useState(0)
  // Сам вышел из группы — событие chat.removed не показывает «Вас удалили»
  const leavingRef = useRef(false)
  // Последнее известное до chat.removed: стор участников забывает чат по тому же событию
  const { members } = useChatMembers(chatId)
  const knownRef = useRef({ chat, members, meId: me?.id })
  useLayoutEffect(() => {
    knownRef.current = { chat, members, meId: me?.id }
  })

  useEffect(() => {
    const controller = new AbortController()
    api.chats.get(chatId, { signal: controller.signal }).then(
      (fresh) => {
        setChat(fresh)
        setStatus('ready')
      },
      (e: unknown) => {
        if (isAborted(e)) return
        setError(e)
        setStatus('error')
      },
    )
    return () => controller.abort()
  }, [chatId, attempt])

  const reload = useCallback(() => setAttempt((n) => n + 1), [])

  const isGroup = chat?.type === 'group'
  useEffect(() => {
    if (isGroup) void loadMembers(chatId)
  }, [chatId, isGroup])

  useEffect(() => {
    const offUpdated = onChatUpdated((updated) => {
      if (updated.id === chatId) reload()
    })
    const offRemoved = onChatRemoved((removedId) => {
      if (removedId !== chatId) return
      forgetMembers(chatId)
      if (!leavingRef.current) {
        const known = knownRef.current
        toast.show({ text: chatRemovedText(known.chat, known.members, known.meId) })
      }
      navigate('/chats', { replace: true })
    })
    const offRecovered = onRecovered(reload)
    return () => {
      offUpdated()
      offRemoved()
      offRecovered()
    }
  }, [chatId, navigate, reload])

  if (status === 'error' && !chat) {
    if (isUnavailable(error)) {
      return (
        <EmptyState
          size="panel"
          icon="chat"
          title="Чат недоступен"
          text="Возможно, вас удалили из группы или чата больше нет"
          action={
            <Button variant="secondary" onClick={() => navigate('/chats')}>
              К чатам
            </Button>
          }
        />
      )
    }
    return (
      <PageError
        title="Не удалось загрузить"
        text={loadErrorText(error)}
        action={
          <Button iconLeft="refresh" onClick={reload}>
            Повторить
          </Button>
        }
      />
    )
  }

  if (!chat || !me) {
    return (
      <div className={styles.details} aria-busy="true">
        <span className="visually-hidden" role="status">
          Загрузка…
        </span>
        <div className={styles.hero} aria-hidden="true">
          <Skeleton variant="circle" size={72} />
          <Skeleton width={160} />
          <Skeleton width={100} />
        </div>
      </div>
    )
  }

  if (chat.type === 'direct') {
    const peer = chat.peer
    return (
      <div className={styles.details}>
        <div className={styles.hero}>
          <Avatar name={peer?.name ?? '?'} colorKey={chatColorKey(chat)} size={72} />
          <h3 className={styles.name}>{peer?.name ?? 'Пользователь'}</h3>
          {peer && <p className={styles.sub}>@{peer.login}</p>}
        </div>
      </div>
    )
  }

  return (
    <GroupDetails
      chat={chat}
      me={me}
      onLocal={setChat}
      onServer={(next) => {
        setChat(next)
        upsertChat(next)
      }}
      onLeft={(groupDeleted) => {
        leavingRef.current = true
        forgetMembers(chat.id)
        removeChat(chat.id)
        toast.show({ text: groupDeleted ? GROUP_DELETED_TEXT : 'Вы покинули группу' })
        navigate('/chats', { replace: true })
      }}
      onLeaving={(value) => {
        leavingRef.current = value
      }}
    />
  )
}

interface GroupDetailsProps {
  chat: Chat
  me: S['Me']
  /** Изменить только панель (оптимистично или откат); в список чатов не попадает. */
  onLocal: (chat: Chat) => void
  /** Ответ сервера: панель и список чатов. */
  onServer: (chat: Chat) => void
  onLeaving: (value: boolean) => void
  /** groupDeleted — вышел владелец-единственный участник, группа удалена. */
  onLeft: (groupDeleted: boolean) => void
}

function GroupDetails({ chat, me, onLocal, onServer, onLeaving, onLeft }: GroupDetailsProps) {
  const isOwner = chat.owner_id === me.id
  const { members, status, error } = useChatMembers(chat.id)
  const [addOpen, setAddOpen] = useState(false)
  const [confirm, setConfirm] = useState<Confirm | null>(null)
  const [confirmLoading, setConfirmLoading] = useState(false)
  // Последняя известная версия чата — для отката оптимистичных изменений
  const chatRef = useRef(chat)
  useLayoutEffect(() => {
    chatRef.current = chat
  })

  const memberIds = new Set((members ?? []).map((m) => m.user.id))
  const count = members?.length ?? chat.member_count
  const soleOwner = isOwner && count === 1

  const removeMember = async (user: S['User']) => {
    setConfirm(null)
    const rollback = removeMemberOptimistic(chat.id, user.id)
    const before = chatRef.current
    onLocal({ ...before, member_count: Math.max(1, before.member_count - 1) })
    try {
      await api.members.remove(chat.id, user.id)
    } catch (e) {
      rollback()
      if (isApiError(e, 'not_found')) {
        // Уже не участник (вышел сам или удалили в другой вкладке)
        void loadMembers(chat.id)
        return
      }
      onLocal({ ...chatRef.current, member_count: chatRef.current.member_count + 1 })
      toast.show({ tone: 'error', text: requestErrorText(e, `Не удалось удалить: ${user.name}`) })
    }
  }

  const transfer = async (user: S['User']) => {
    setConfirmLoading(true)
    try {
      const next = await api.members.transferOwnership(chat.id, { user_id: user.id })
      onServer(next)
      void loadMembers(chat.id)
      setConfirm(null)
      toast.show({ tone: 'success', text: `Группа передана: ${user.name}` })
    } catch (e) {
      toast.show({ tone: 'error', text: requestErrorText(e, 'Не удалось передать группу') })
    } finally {
      setConfirmLoading(false)
    }
  }

  // deleting — владелец-единственный участник: 204 значит, что группа удалена
  const leave = async (deleting: boolean) => {
    setConfirmLoading(true)
    onLeaving(true)
    try {
      await api.members.remove(chat.id, me.id)
      setConfirm(null)
      onLeft(deleting)
    } catch (e) {
      onLeaving(false)
      setConfirmLoading(false)
      if (isApiError(e, 'owner_must_transfer')) {
        setConfirm(null)
        toast.show({
          tone: 'error',
          text: 'Вы создатель группы. Чтобы выйти, сначала передайте её другому участнику',
        })
        return
      }
      toast.show({ tone: 'error', text: requestErrorText(e, 'Не удалось выйти из группы') })
    }
  }

  const onConfirm = () => {
    if (!confirm) return
    if (confirm.kind === 'remove') void removeMember(confirm.user)
    else if (confirm.kind === 'transfer') void transfer(confirm.user)
    else void leave(confirm.kind === 'delete')
  }

  const ordered = members ? orderMembers(members) : undefined

  return (
    <div className={styles.details}>
      <div className={styles.hero}>
        <Avatar name={chat.title ?? 'Группа'} colorKey={chatColorKey(chat)} size={72} />
        <GroupTitle chat={chat} editable={isOwner} onLocal={onLocal} onServer={onServer} />
        <p className={styles.sub}>{membersCountText(count)}</p>
      </div>

      {isOwner && (
        <Button variant="secondary" iconLeft="userPlus" fullWidth onClick={() => setAddOpen(true)}>
          Добавить участников
        </Button>
      )}

      <section className={styles.members} aria-labelledby={`members-${chat.id}`}>
        <h4 id={`members-${chat.id}`} className={styles.sectionTitle}>
          Участники
        </h4>
        {status === 'error' && !members ? (
          <div className={styles.inlineError} role="alert">
            <p>{loadErrorText(error)}</p>
            <Button
              variant="secondary"
              size="s"
              iconLeft="refresh"
              onClick={() => void loadMembers(chat.id)}
            >
              Повторить
            </Button>
          </div>
        ) : !ordered ? (
          <div aria-busy="true" className={styles.memberList}>
            <span className="visually-hidden" role="status">
              Загрузка участников…
            </span>
            {[0, 1, 2].map((i) => (
              <UserRowSkeleton key={i} />
            ))}
          </div>
        ) : (
          <ul className={styles.memberList} aria-label="Участники">
            {ordered.map((member) => (
              <li key={member.user.id}>
                <MemberRow
                  meId={me.id}
                  user={member.user}
                  tags={
                    <>
                      {member.is_owner && <Tag tone="accent">Создатель</Tag>}
                      {member.user.id === me.id && <Tag>Вы</Tag>}
                    </>
                  }
                  action={
                    isOwner && member.user.id !== me.id ? (
                      <Menu
                        align="end"
                        label={`Действия: ${member.user.name}`}
                        items={[
                          {
                            id: 'transfer',
                            label: 'Сделать создателем',
                            icon: 'crown',
                            onSelect: () => setConfirm({ kind: 'transfer', user: member.user }),
                          },
                          {
                            id: 'remove',
                            label: 'Удалить из группы',
                            icon: 'trash',
                            danger: true,
                            onSelect: () => setConfirm({ kind: 'remove', user: member.user }),
                          },
                        ]}
                        trigger={(props) => (
                          <IconButton
                            {...props}
                            icon="more"
                            label={`Ещё: ${member.user.name}`}
                            size={32}
                          />
                        )}
                      />
                    ) : undefined
                  }
                />
              </li>
            ))}
          </ul>
        )}
      </section>

      {soleOwner ? (
        <Button
          variant="dangerText"
          iconLeft="logOut"
          className={styles.leave}
          onClick={() => setConfirm({ kind: 'delete' })}
        >
          Выйти и удалить группу
        </Button>
      ) : isOwner ? (
        <p className={styles.hint}>Чтобы покинуть группу, сначала передайте её другому участнику</p>
      ) : (
        <Button
          variant="dangerText"
          iconLeft="logOut"
          className={styles.leave}
          onClick={() => setConfirm({ kind: 'leave' })}
        >
          Покинуть группу
        </Button>
      )}

      <AddMembersDialog
        open={addOpen}
        onClose={() => setAddOpen(false)}
        chatId={chat.id}
        memberIds={memberIds}
        onAdded={(items) => {
          onLocal({ ...chatRef.current, member_count: items.length })
          // Свежий чат с сервера — для списка чатов (не затирать call, owner_id и т. п.)
          api.chats.get(chat.id).then(onServer, () => undefined)
        }}
      />

      <ConfirmDialog
        open={confirm !== null}
        loading={confirmLoading}
        danger={confirm?.kind !== 'transfer'}
        {...confirmTexts(confirm)}
        onConfirm={onConfirm}
        onCancel={() => setConfirm(null)}
      />
    </div>
  )
}

/** Владелец первым, остальные — как прислал сервер (по имени). */
function orderMembers(members: Member[]): Member[] {
  const owner = members.filter((m) => m.is_owner)
  return [...owner, ...members.filter((m) => !m.is_owner)]
}

function confirmTexts(confirm: Confirm | null): {
  title: string
  text?: string
  confirmLabel: string
} {
  // Имена не склоняем, поэтому имя — в тексте, где падеж не нужен
  if (confirm?.kind === 'remove') {
    return {
      title: 'Удалить из группы?',
      text: `${confirm.user.name} больше не увидит эту группу`,
      confirmLabel: 'Удалить',
    }
  }
  if (confirm?.kind === 'transfer') {
    return {
      title: 'Передать группу?',
      text: `Создателем станет ${confirm.user.name}. Вы останетесь участником`,
      confirmLabel: 'Передать',
    }
  }
  if (confirm?.kind === 'delete') {
    return {
      title: 'Удалить группу?',
      text: 'Вы единственный участник. Группа и вся переписка будут удалены без возможности восстановления',
      confirmLabel: 'Выйти и удалить',
    }
  }
  return {
    title: 'Покинуть группу?',
    text: 'Вернуться можно, только если вас добавят снова',
    confirmLabel: 'Покинуть',
  }
}

interface GroupTitleProps {
  chat: Chat
  editable: boolean
  onLocal: (chat: Chat) => void
  onServer: (chat: Chat) => void
}

/** Название группы и «Переименовать» → поле на месте с «Сохранить» / «Отмена». */
function GroupTitle({ chat, editable, onLocal, onServer }: GroupTitleProps) {
  const isMobile = useIsMobile()
  const [editing, setEditing] = useState(false)
  const [value, setValue] = useState('')
  const [error, setError] = useState<string>()
  const renameButtonRef = useRef<HTMLButtonElement>(null)

  const start = () => {
    setValue(chat.title ?? '')
    setError(undefined)
    setEditing(true)
  }

  const stop = () => {
    setEditing(false)
    // Фокус возвращается на «Переименовать» после того, как кнопка снова появится
    window.setTimeout(() => renameButtonRef.current?.focus())
  }

  const save = async (event: FormEvent) => {
    event.preventDefault()
    const code = checkGroupTitle(value)
    if (code) {
      setError(groupTitleMessage(code))
      return
    }
    const title = normalizeGroupTitle(value)
    if (title === chat.title) {
      stop()
      return
    }
    // Оптимистично: новое название сразу, откат при ошибке
    const before = chat
    onLocal({ ...chat, title })
    stop()
    try {
      onServer(await api.chats.update(chat.id, { title }))
    } catch (e) {
      onLocal(before)
      const field = fieldErrors(e).title
      if (isApiError(e, 'validation_failed') && field) {
        setValue(title)
        setError(groupTitleMessage(field))
        setEditing(true)
        return
      }
      toast.show({ tone: 'error', text: requestErrorText(e, 'Не удалось переименовать группу') })
    }
  }

  if (editing) {
    return (
      <form className={styles.rename} onSubmit={(e) => void save(e)} noValidate>
        <TextField
          aria-label="Название группы"
          size={isMobile ? 'l' : 'm'}
          value={value}
          error={error}
          autoFocus
          autoComplete="off"
          onChange={(e) => {
            setValue(e.target.value)
            setError(undefined)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.preventDefault()
              stop()
            }
          }}
        />
        <div className={styles.renameActions}>
          <Button variant="secondary" size="s" onClick={stop}>
            Отмена
          </Button>
          <Button type="submit" size="s">
            Сохранить
          </Button>
        </div>
      </form>
    )
  }

  return (
    <>
      <h3 className={styles.name}>{chat.title}</h3>
      {editable && (
        <Button ref={renameButtonRef} variant="text" size="s" onClick={start}>
          Переименовать
        </Button>
      )}
    </>
  )
}

/** Участник группы с точкой «в сети» (у себя точки нет). */
function MemberRow({ meId, ...props }: UserStaticRowProps & { meId: number }) {
  const online = usePresence(props.user.id === meId ? null : props.user.id)?.online ?? false
  return <UserStaticRow {...props} online={online} />
}
