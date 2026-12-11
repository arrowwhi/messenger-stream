import type { CallParticipantView, TileAvatarSize } from '@/features/call/model'
import { participantKey } from '@/features/call/model'
import { cx } from '@/shared/lib/cx'
import { Avatar, Icon, Spinner, Tag } from '@/shared/ui'
import styles from './ParticipantTile.module.css'

export interface ParticipantTileProps {
  participant: CallParticipantView
  /** tile — плитка сетки; compact — строка (лента при показе экрана, нехватка места). */
  variant?: 'tile' | 'compact'
  avatarSize?: TileAvatarSize
  /** Свой обрыв связи: все плитки затемнены (E9). */
  dimmed?: boolean
  className?: string
}

/**
 * Плитка участника (DESIGN.md §2.3): аватар, имя, метки «Вы»/«Гость»; говорит — зелёная
 * рамка и кольцо аватара; значки «микрофон выключен» и «показывает экран»; при обрыве —
 * затемнение и «Переподключается…».
 */
export function ParticipantTile({
  participant: p,
  variant = 'tile',
  avatarSize = 72,
  dimmed = false,
  className,
}: ParticipantTileProps) {
  const micOff = p.muted || !p.micAvailable
  const lost = p.connection !== 'connected'
  const speaking = p.speaking && !micOff && !lost
  const compact = variant === 'compact'

  return (
    <div
      className={cx(styles.tile, className)}
      data-variant={variant}
      data-speaking={speaking || undefined}
      data-lost={lost || undefined}
      data-dimmed={dimmed || undefined}
    >
      <Avatar
        name={p.name}
        colorKey={participantKey(p)}
        size={compact ? 48 : avatarSize}
        speaking={speaking}
        className={styles.avatar}
      />
      <div className={styles.caption}>
        <span className={styles.name}>{p.name}</span>
        {(p.isGuest || p.isSelf) && (
          <span className={styles.tags}>
            {p.isGuest && <Tag>Гость</Tag>}
            {p.isSelf && <Tag>Вы</Tag>}
          </span>
        )}
      </div>
      <div className={styles.badges}>
        {p.sharingScreen && (
          <span className={styles.badge} data-kind="screen">
            <Icon name="screenShare" size={16} label="Показывает экран" />
          </span>
        )}
        {micOff && (
          <span className={styles.badge} data-kind="mic">
            <Icon
              name="micOff"
              size={16}
              label={p.micAvailable ? 'Микрофон выключен' : 'Без микрофона'}
            />
          </span>
        )}
      </div>
      {lost && (
        <div className={styles.lost}>
          <Spinner size={compact ? 16 : 20} />
          <span className={styles.lostText}>
            {p.connection === 'connecting' ? 'Подключается…' : 'Переподключается…'}
          </span>
        </div>
      )}
    </div>
  )
}
