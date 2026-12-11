import { useState } from 'react'
import { typingLabel } from '../lib/typingLabel'
import { useTypingNames } from '../lib/useTypingNames'
import styles from './TypingIndicator.module.css'

export interface TypingIndicatorProps {
  chatId: number
  meId: number
}

/** Имя на время загрузки профиля. */
const UNKNOWN = 'Участник'

/**
 * Строка «печатает…» над полем ввода (DESIGN.md §2.2): три точки и текст. Пустая строка
 * места не занимает. Диктор слышит только смену набора печатающих: озвучиваемый текст
 * обновляется при смене состава (когда имена загружены), а не на каждый кадр `chat.typing`.
 */
export function TypingIndicator({ chatId, meId }: TypingIndicatorProps) {
  const { ids, names } = useTypingNames(chatId, meId)
  const label = typingLabel(names.map((name) => name ?? UNKNOWN))
  const setKey = ids.join(',')
  const ready = names.every((name) => name !== undefined)

  // Озвучиваемый текст — производное состояние: обновляется во время рендера, только
  // когда сменился набор и имена готовы (иначе «Участник» сменился бы именем и прозвучал дважды).
  const [spoken, setSpoken] = useState({ key: '', text: '' })
  if (spoken.key !== setKey && ready) setSpoken({ key: setKey, text: label })

  return (
    <>
      <div className={styles.line} aria-hidden="true" data-empty={ids.length === 0 || undefined}>
        {ids.length > 0 && (
          <>
            <span className={styles.dots}>
              <span />
              <span />
              <span />
            </span>
            <span className={styles.text}>{label}</span>
          </>
        )}
      </div>
      <span className="visually-hidden" aria-live="polite">
        {spoken.text}
      </span>
    </>
  )
}
