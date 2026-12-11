import {
  chooseGridLayout,
  participantKey,
  useStableParticipants,
  type CallParticipantView,
} from '@/features/call/model'
import { useMediaQuery } from '@/shared/hooks/useMediaQuery'
import { LOW_HEIGHT_QUERY, MOBILE_QUERY } from '@/shared/config/breakpoints'
import { ParticipantTile } from '../ParticipantTile'
import { useElementSize } from '../lib/useElementSize'
import styles from './TileGrid.module.css'

export interface TileGridProps {
  participants: readonly CallParticipantView[]
  dimmed?: boolean
}

/**
 * Сетка плиток на 1–5 участников (DESIGN.md §1.4, §2.3). Раскладку выбирает
 * chooseGridLayout по размеру области; порядок плиток стабилен (useStableParticipants).
 */
export function TileGrid({ participants, dimmed = false }: TileGridProps) {
  const ordered = useStableParticipants(participants)
  const [ref, size] = useElementSize<HTMLDivElement>()
  const lowHeight = useMediaQuery(LOW_HEIGHT_QUERY)
  const mobile = useMediaQuery(MOBILE_QUERY)
  const gap = mobile ? 8 : 12

  const layout = chooseGridLayout({
    count: ordered.length,
    width: size.width,
    height: size.height,
    lowHeight,
    gap,
  })

  const rows = layout.rows.map((count, rowIndex) => {
    const start = layout.rows.slice(0, rowIndex).reduce((sum, n) => sum + n, 0)
    return ordered.slice(start, start + count)
  })

  return (
    <div ref={ref} className={styles.area}>
      {size.width > 0 && (
        <div
          role="list"
          aria-label="Участники звонка"
          className={styles.grid}
          data-compact={layout.compact || undefined}
          style={{ gap }}
        >
          {rows.map((row, rowIndex) => {
            const stretch =
              layout.compact || (layout.stretchLastRow && rowIndex === rows.length - 1)
            return (
              <div key={rowIndex} role="presentation" className={styles.row} style={{ gap }}>
                {row.map((p) => (
                  <div
                    key={participantKey(p)}
                    role="listitem"
                    className={styles.cell}
                    style={stretch ? undefined : { flexBasis: layout.cell.width }}
                    data-stretch={stretch || undefined}
                  >
                    <ParticipantTile
                      participant={p}
                      variant={layout.compact ? 'compact' : 'tile'}
                      avatarSize={layout.avatarSize}
                      dimmed={dimmed}
                      className={styles.tile}
                    />
                  </div>
                ))}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
