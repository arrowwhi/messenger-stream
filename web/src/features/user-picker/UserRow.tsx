import type { ReactNode } from 'react'
import type { S } from '@/api'
import { userColorKey } from '@/entities/user'
import { Avatar, CheckCircle, Icon, Skeleton, Spinner, type IconName } from '@/shared/ui'
import styles from './UserPicker.module.css'

interface UserInfoProps {
  user: S['User']
  /** Метки рядом с именем («Создатель», «Вы»). */
  tags?: ReactNode
  /** Точка «в сети» у аватара. */
  online?: boolean
  /**
   * Статус после логина: «@anna · в сети», «@anna · был(а) в сети …». Видимый текст
   * озвучивается сам, поэтому скрытое «, в сети» у имени при нём не добавляется.
   */
  status?: string
}

function UserInfo({ user, tags, online = false, status }: UserInfoProps) {
  return (
    <>
      <Avatar name={user.name} colorKey={userColorKey(user.id)} size={40} online={online} />
      <span className={styles.text}>
        <span className={styles.nameLine}>
          <span className={styles.name}>{user.name}</span>
          {online && !status && <span className="visually-hidden">, в сети</span>}
          {tags}
        </span>
        <span className={styles.login}>
          @{user.login}
          {status && (
            <>
              <span aria-hidden="true"> · </span>
              {status}
            </>
          )}
        </span>
      </span>
    </>
  )
}

export interface UserNavigateRowProps {
  user: S['User']
  onClick: () => void
  /** Идёт открытие чата: спиннер вместо шеврона. */
  pending?: boolean
  disabled?: boolean
}

/** Элемент списка пользователей, режим «переход»: вся строка — кнопка, справа шеврон. */
export function UserNavigateRow({ user, onClick, pending, disabled }: UserNavigateRowProps) {
  return (
    <button
      type="button"
      className={styles.row}
      data-interactive
      onClick={onClick}
      disabled={disabled}
      aria-busy={pending || undefined}
    >
      <UserInfo user={user} />
      <span className={styles.trailing} aria-hidden="true">
        {pending ? <Spinner size={20} /> : <Icon name="chevronRight" size={20} />}
      </span>
    </button>
  )
}

export interface UserSelectRowProps {
  user: S['User']
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
}

/**
 * Элемент списка пользователей, режим «выбор»: строка нажимается целиком, внутри —
 * нативный чекбокс (клавиатура: Tab до него, Space переключает).
 */
export function UserSelectRow({ user, checked, onChange, disabled }: UserSelectRowProps) {
  return (
    <div
      className={styles.row}
      data-interactive={!disabled || undefined}
      data-selected={checked || undefined}
      onClick={() => {
        if (!disabled) onChange(!checked)
      }}
    >
      <UserInfo user={user} />
      {/* Чекбокс сам переключается по клику — строка его клик не обрабатывает повторно */}
      <span className={styles.trailing} onClick={(event) => event.stopPropagation()}>
        <CheckCircle
          checked={checked}
          onChange={onChange}
          disabled={disabled}
          label={`${user.name}, @${user.login}`}
          hideLabel
        />
      </span>
    </div>
  )
}

export interface UserStaticRowProps {
  user: S['User']
  tags?: ReactNode
  /** Действие справа (например, меню «ещё»). */
  action?: ReactNode
  /** Точка «в сети» у аватара. */
  online?: boolean
  /** Статус после логина: «в сети», «был(а) в сети …»; пусто — только логин. */
  status?: string
}

/** Элемент списка пользователей, режим «участник группы». */
export function UserStaticRow({ user, tags, action, online, status }: UserStaticRowProps) {
  return (
    <div className={styles.row}>
      <UserInfo user={user} tags={tags} online={online} status={status} />
      {action && <span className={styles.trailing}>{action}</span>}
    </div>
  )
}

export interface ActionRowProps {
  icon: IconName
  label: string
  onClick: () => void
}

/** Пункт-действие в начале списка («Создать группу»). */
export function ActionRow({ icon, label, onClick }: ActionRowProps) {
  return (
    <button type="button" className={styles.row} data-interactive onClick={onClick}>
      <span className={styles.actionIcon} aria-hidden="true">
        <Icon name={icon} size={20} />
      </span>
      <span className={styles.text}>
        <span className={styles.actionLabel}>{label}</span>
      </span>
    </button>
  )
}

/** Заглушка строки на время загрузки. */
export function UserRowSkeleton() {
  return (
    <div className={styles.row} aria-hidden="true">
      <Skeleton variant="circle" size={40} />
      <span className={styles.skeletonLines}>
        <Skeleton width="45%" />
        <Skeleton width="30%" />
      </span>
    </div>
  )
}
