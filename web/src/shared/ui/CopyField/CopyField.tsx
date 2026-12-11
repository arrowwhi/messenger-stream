import { useEffect, useRef, useState } from 'react'
import { cx } from '@/shared/lib/cx'
import { Button } from '../Button'
import { TextField } from '../TextField'
import styles from './CopyField.module.css'

export interface CopyFieldProps {
  value: string
  label?: string
  /** Вызывается после успешного копирования (например, чтобы показать тост). */
  onCopied?: () => void
  /**
   * Копирование не удалось (нет доступа к буферу): текст в поле уже выделен — можно
   * подсказать скопировать вручную.
   */
  onCopyFailed?: () => void
  className?: string
}

const COPIED_MS = 2000

async function copyText(text: string, input: HTMLInputElement | null): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    // Нет доступа к буферу (не HTTPS, запрет браузера) — выделяем текст для ручного копирования
    input?.select()
    return false
  }
}

/** Поле со ссылкой только для чтения и кнопкой «Копировать» → «Скопировано». */
export function CopyField({ value, label, onCopied, onCopyFailed, className }: CopyFieldProps) {
  const [copied, setCopied] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(false), COPIED_MS)
    return () => window.clearTimeout(timer)
  }, [copied])

  const handleCopy = async () => {
    if (await copyText(value, inputRef.current)) {
      setCopied(true)
      onCopied?.()
    } else {
      onCopyFailed?.()
    }
  }

  return (
    <div className={cx(styles.root, className)}>
      <TextField
        ref={inputRef}
        label={label}
        aria-label={label ? undefined : 'Ссылка'}
        value={value}
        readOnly
        onFocus={(event) => event.currentTarget.select()}
        className={styles.field}
      />
      <Button
        variant="secondary"
        iconLeft={copied ? 'check' : 'copy'}
        onClick={() => void handleCopy()}
        className={styles.button}
        aria-live="polite"
      >
        {copied ? 'Скопировано' : 'Копировать'}
      </Button>
    </div>
  )
}
