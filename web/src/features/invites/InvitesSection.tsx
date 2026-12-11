import { useCallback, useEffect, useRef, useState } from 'react'
import { api, isAborted, isApiError, makePager, type Pager, type S } from '@/api'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Button, ConfirmDialog, Skeleton, toast } from '@/shared/ui'
import { CreateInviteDialog } from './CreateInviteDialog'
import { copyToClipboard, inviteLink } from './inviteLink'
import { useCreateInvite } from './useCreateInvite'
import styles from './Invites.module.css'

type Invite = S['Invite']

function listErrorText(e: unknown): string {
  return isApiError(e, 'network')
    ? 'Нет соединения с сервером. Проверьте интернет'
    : 'Не удалось загрузить приглашения'
}

function revokeErrorText(e: unknown): string {
  if (isApiError(e, 'network')) return 'Нет соединения. Приглашение не отозвано'
  if (isApiError(e, 'not_found')) return 'Приглашение не найдено'
  return 'Не удалось отозвать приглашение'
}

/**
 * Раздел «Приглашения» в настройках (C1, C2): кнопка «Создать приглашение», список
 * «Строка инвайта» с копированием и отзывом. Заголовок раздела рисует страница настроек;
 * внешних отступов у панели нет. Данные грузит сама.
 */
export function InvitesSection() {
  const isMobile = useIsMobile()
  const [items, setItems] = useState<Invite[]>([])
  const [status, setStatus] = useState<'loading' | 'ready' | 'error'>('loading')
  const [error, setError] = useState<unknown>(null)
  const [hasMore, setHasMore] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [revoking, setRevoking] = useState<Invite | null>(null)
  const pagerRef = useRef<Pager<Invite> | null>(null)
  const signalRef = useRef<AbortSignal | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    const pager = makePager((cursor, signal) => api.invites.list({ cursor }, { signal }))
    pagerRef.current = pager
    signalRef.current = controller.signal
    pager.next(controller.signal).then(
      (page) => {
        setItems(page)
        setHasMore(!pager.done)
        setStatus('ready')
      },
      (e: unknown) => {
        if (isAborted(e)) return
        setError(e)
        setStatus('error')
      },
    )
    return () => controller.abort()
  }, [attempt])

  const reload = useCallback(() => {
    setStatus('loading')
    setAttempt((n) => n + 1)
  }, [])

  const loadMore = async () => {
    const pager = pagerRef.current
    if (!pager || loadingMore) return
    setLoadingMore(true)
    try {
      const page = await pager.next(signalRef.current ?? undefined)
      setItems((prev) => {
        const seen = new Set(prev.map((i) => i.id))
        return [...prev, ...page.filter((i) => !seen.has(i.id))]
      })
      setHasMore(!pager.done)
    } catch (e) {
      if (!isAborted(e)) toast.show({ tone: 'error', text: listErrorText(e) })
    } finally {
      setLoadingMore(false)
    }
  }

  const onCreated = useCallback((invite: Invite) => {
    setItems((prev) => [invite, ...prev.filter((i) => i.id !== invite.id)])
  }, [])
  const creating = useCreateInvite(onCreated)

  const revoke = async (invite: Invite) => {
    setRevoking(null)
    const index = items.findIndex((i) => i.id === invite.id)
    setItems((prev) => prev.filter((i) => i.id !== invite.id))
    try {
      await api.invites.revoke(invite.id)
      toast.show({ text: 'Приглашение отозвано' })
    } catch (e) {
      if (isApiError(e, 'invite_used')) {
        toast.show({ text: 'Этим приглашением уже воспользовались — отозвать нельзя' })
        reload()
        return
      }
      if (isApiError(e, 'not_found')) {
        // Уже отозвано (например, в другой вкладке) — строку не возвращаем
        return
      }
      setItems((prev) => {
        if (prev.some((i) => i.id === invite.id)) return prev
        const next = [...prev]
        next.splice(Math.max(0, Math.min(index, next.length)), 0, invite)
        return next
      })
      toast.show({ tone: 'error', text: revokeErrorText(e) })
    }
  }

  return (
    <div className={styles.section} aria-busy={status === 'loading' || undefined}>
      <Button
        iconLeft="plus"
        fullWidth={isMobile}
        size={isMobile ? 'l' : 'm'}
        loading={creating.pending}
        className={styles.create}
        onClick={() => void creating.create()}
      >
        Создать приглашение
      </Button>

      {status === 'loading' && (
        <div className={styles.list} aria-hidden="true">
          {[0, 1].map((i) => (
            <div key={i} className={styles.skeletonRow}>
              <Skeleton width="70%" />
              <Skeleton width="35%" />
            </div>
          ))}
          <span className="visually-hidden" role="status">
            Загрузка приглашений…
          </span>
        </div>
      )}

      {status === 'error' && (
        <div className={styles.error} role="alert">
          <p>{listErrorText(error)}</p>
          <Button variant="secondary" size="s" iconLeft="refresh" onClick={reload}>
            Повторить
          </Button>
        </div>
      )}

      {status === 'ready' && items.length === 0 && (
        <p className={styles.empty}>Вы пока никого не приглашали</p>
      )}

      {status === 'ready' && items.length > 0 && (
        <ul className={styles.list} aria-label="Приглашения">
          {items.map((invite) => (
            <InviteRow key={invite.id} invite={invite} onRevoke={() => setRevoking(invite)} />
          ))}
        </ul>
      )}

      {status === 'ready' && hasMore && (
        <Button
          variant="text"
          size="s"
          loading={loadingMore}
          className={styles.more}
          onClick={() => void loadMore()}
        >
          Показать ещё
        </Button>
      )}

      <CreateInviteDialog invite={creating.invite} onClose={creating.close} />
      <ConfirmDialog
        open={revoking !== null}
        title="Отозвать приглашение?"
        text="Ссылка перестанет работать. Активное приглашение можно создать заново."
        confirmLabel="Отозвать"
        danger
        onConfirm={() => {
          if (revoking) void revoke(revoking)
        }}
        onCancel={() => setRevoking(null)}
      />
    </div>
  )
}

const COPIED_MS = 2000

function InviteRow({ invite, onRevoke }: { invite: Invite; onRevoke: () => void }) {
  const [copied, setCopied] = useState(false)
  const linkRef = useRef<HTMLSpanElement>(null)
  const link = inviteLink(invite.code)
  const active = invite.status === 'active'

  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(false), COPIED_MS)
    return () => window.clearTimeout(timer)
  }, [copied])

  const copy = async () => {
    if (await copyToClipboard(link)) {
      setCopied(true)
      toast.show({ tone: 'success', text: 'Ссылка скопирована' })
      return
    }
    // Нет доступа к буферу — выделяем ссылку для ручного копирования
    const node = linkRef.current
    const selection = window.getSelection()
    if (node && selection) {
      const range = document.createRange()
      range.selectNodeContents(node)
      selection.removeAllRanges()
      selection.addRange(range)
    }
    toast.show({ text: 'Скопируйте ссылку вручную' })
  }

  return (
    <li className={styles.row}>
      <div className={styles.info}>
        <span ref={linkRef} className={styles.link} title={link} data-used={!active || undefined}>
          {link}
        </span>
        <span className={styles.status} data-status={invite.status}>
          {active ? 'Активно' : `Использовано: ${invite.used_by?.name ?? 'пользователь удалён'}`}
        </span>
      </div>
      {active && (
        <div className={styles.actions}>
          <Button
            variant="secondary"
            size="s"
            iconLeft={copied ? 'check' : 'copy'}
            aria-label={copied ? 'Ссылка скопирована' : 'Копировать ссылку'}
            onClick={() => void copy()}
          >
            {copied ? 'Скопировано' : 'Копировать'}
          </Button>
          <Button
            variant="dangerText"
            size="s"
            aria-label="Отозвать приглашение"
            onClick={onRevoke}
          >
            Отозвать
          </Button>
        </div>
      )}
    </li>
  )
}
