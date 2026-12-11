import {
  useCallback,
  useId,
  useRef,
  useState,
  type ChangeEvent,
  type InputHTMLAttributes,
  type Ref,
} from 'react'
import { cx } from '@/shared/lib/cx'
import { Icon, type IconName } from '../Icon'
import { IconButton } from '../IconButton'
import type { PreviewState } from '../types'
import styles from './TextField.module.css'

export interface TextFieldAction {
  icon: IconName
  label: string
  onClick: () => void
}

export interface TextFieldProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'size'> {
  /** Подпись над полем. Без неё задайте aria-label. */
  label?: string
  /** Подсказка под полем. При ошибке вместо неё показывается текст ошибки. */
  hint?: string
  /** Текст ошибки: красная граница, aria-invalid. */
  error?: string
  size?: 'm' | 'l'
  /** Иконка слева (например, поиск). */
  iconLeft?: IconName
  /** Кнопка справа (например, «Копировать»). */
  action?: TextFieldAction
  /** Кнопка «Показать / скрыть пароль» (для type="password"). */
  passwordToggle?: boolean
  /** Кнопка «Очистить», когда поле не пустое. */
  clearable?: boolean
  ref?: Ref<HTMLInputElement>
  'data-preview'?: PreviewState
}

/** Очищает поле так, чтобы сработал onChange — и в управляемом, и в неуправляемом режиме. */
function clearInput(input: HTMLInputElement) {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
  setter?.call(input, '')
  input.dispatchEvent(new Event('input', { bubbles: true }))
}

/** Поле ввода (DESIGN.md §2.1). */
export function TextField({
  label,
  hint,
  error,
  size = 'm',
  iconLeft,
  action,
  passwordToggle = false,
  clearable = false,
  type = 'text',
  id,
  className,
  disabled,
  value,
  defaultValue,
  onChange,
  ref,
  'aria-describedby': describedBy,
  'data-preview': preview,
  ...rest
}: TextFieldProps) {
  const autoId = useId()
  const inputId = id ?? `field-${autoId}`
  const messageId = `${inputId}-message`
  const inputRef = useRef<HTMLInputElement | null>(null)
  const [revealed, setRevealed] = useState(false)
  const [innerValue, setInnerValue] = useState(String(defaultValue ?? ''))

  const currentValue = value !== undefined ? String(value) : innerValue
  const message = error || hint

  const setRefs = useCallback(
    (node: HTMLInputElement | null) => {
      inputRef.current = node
      if (typeof ref === 'function') ref(node)
      else if (ref) ref.current = node
    },
    [ref],
  )

  const handleChange = (event: ChangeEvent<HTMLInputElement>) => {
    if (value === undefined) setInnerValue(event.target.value)
    onChange?.(event)
  }

  const handleClear = () => {
    const input = inputRef.current
    if (!input) return
    clearInput(input)
    input.focus()
  }

  return (
    <div className={cx(styles.root, className)}>
      {label && (
        <label htmlFor={inputId} className={styles.label}>
          {label}
        </label>
      )}
      <div
        className={styles.control}
        data-size={size}
        data-invalid={error ? true : undefined}
        data-disabled={disabled || undefined}
        data-preview={preview}
      >
        {iconLeft && <Icon name={iconLeft} size={20} className={styles.iconLeft} />}
        <input
          ref={setRefs}
          id={inputId}
          type={passwordToggle && revealed ? 'text' : type}
          className={styles.input}
          disabled={disabled}
          value={value}
          defaultValue={defaultValue}
          onChange={handleChange}
          aria-invalid={error ? true : undefined}
          aria-describedby={cx(message && messageId, describedBy) || undefined}
          {...rest}
        />
        {clearable && currentValue !== '' && !disabled && (
          <IconButton icon="close" label="Очистить" size={32} onClick={handleClear} />
        )}
        {passwordToggle && (
          <IconButton
            icon={revealed ? 'eyeOff' : 'eye'}
            label={revealed ? 'Скрыть пароль' : 'Показать пароль'}
            size={32}
            disabled={disabled}
            onClick={() => setRevealed((v) => !v)}
          />
        )}
        {action && (
          <IconButton
            icon={action.icon}
            label={action.label}
            size={32}
            disabled={disabled}
            onClick={action.onClick}
          />
        )}
      </div>
      {message && (
        <p id={messageId} className={error ? styles.error : styles.hint}>
          {message}
        </p>
      )}
    </div>
  )
}
