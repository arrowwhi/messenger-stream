import { useEffect, useRef, type KeyboardEvent } from 'react'
import { REACTION_EMOJIS, type Emoji } from '@/entities/message'
import { Icon } from '@/shared/ui'
import styles from './ReactionPicker.module.css'

export interface ReactionPickerProps {
  /** Моя реакция на сообщение — отмечена. */
  selected: Emoji | null
  onPick: (emoji: Emoji) => void
  onReply: () => void
  /** Копировать текст (только в листе на сенсорных экранах). */
  onCopy?: () => void
  /** `popover` — компактно у сообщения; `sheet` — крупно, для нижнего листа. */
  variant: 'popover' | 'sheet'
  /** Фокус на первую эмодзи при показе (поповер, открытый с клавиатуры или мышью). */
  autoFocus?: boolean
}

const ITEMS = '[data-picker-item]'

/**
 * Панель реакций (DESIGN.md §2.2): ряд из шести эмодзи и пункт «Ответить» (в листе ещё
 * «Копировать текст»). Стрелки и Home/End ходят по всем кнопкам по кругу.
 */
export function ReactionPicker({
  selected,
  onPick,
  onReply,
  onCopy,
  variant,
  autoFocus = false,
}: ReactionPickerProps) {
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (autoFocus) ref.current?.querySelector<HTMLElement>(ITEMS)?.focus()
  }, [autoFocus])

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const buttons = Array.from(ref.current?.querySelectorAll<HTMLElement>(ITEMS) ?? [])
    const index = buttons.indexOf(document.activeElement as HTMLElement)
    const last = buttons.length - 1
    let next: number | null = null
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown')
      next = index >= last ? 0 : index + 1
    if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') next = index <= 0 ? last : index - 1
    if (event.key === 'Home') next = 0
    if (event.key === 'End') next = last
    if (next === null) return
    event.preventDefault()
    buttons[next]?.focus()
  }

  return (
    <div ref={ref} className={styles.picker} data-variant={variant} onKeyDown={onKeyDown}>
      <div className={styles.emojis} role="group" aria-label="Реакции">
        {REACTION_EMOJIS.map((emoji) => {
          const active = emoji === selected
          return (
            <button
              key={emoji}
              type="button"
              className={styles.emoji}
              data-picker-item=""
              aria-pressed={active}
              aria-label={active ? `${emoji}, убрать реакцию` : emoji}
              onClick={() => onPick(emoji)}
            >
              <span aria-hidden="true">{emoji}</span>
            </button>
          )
        })}
      </div>
      <div className={styles.items}>
        <button type="button" className={styles.item} data-picker-item="" onClick={onReply}>
          <Icon name="reply" size={20} />
          <span>Ответить</span>
        </button>
        {onCopy && (
          <button type="button" className={styles.item} data-picker-item="" onClick={onCopy}>
            <Icon name="copy" size={20} />
            <span>Копировать текст</span>
          </button>
        )}
      </div>
    </div>
  )
}
