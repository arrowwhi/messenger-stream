// @vitest-environment jsdom
import { act, render } from '@testing-library/react'
import { useLayoutEffect } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useModalDialog } from './useModalDialog'

// В jsdom нет методов <dialog>. Здесь они ведут себя как в браузере: close() снимает
// open сразу, а событие close приходит позже — когда тест вызовет deliverCloses().
const pending: HTMLDialogElement[] = []
const original = {
  showModal: HTMLDialogElement.prototype.showModal,
  close: HTMLDialogElement.prototype.close,
}

function deliverCloses() {
  for (const dialog of pending.splice(0)) dialog.dispatchEvent(new Event('close'))
}

/** Браузер закрыл окно сам: неотменяемый cancel (повторный Esc в Chrome) и close. */
function browserCloses(dialog: HTMLDialogElement) {
  dialog.dispatchEvent(new Event('cancel', { cancelable: false }))
  dialog.close()
}

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) {
    this.setAttribute('open', '')
  }
  HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) {
    if (!this.open) return
    this.removeAttribute('open')
    pending.push(this)
  }
})

afterEach(() => {
  pending.length = 0
  HTMLDialogElement.prototype.showModal = original.showModal
  HTMLDialogElement.prototype.close = original.close
  vi.useRealTimers()
})

function TestDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const dialog = useModalDialog(open, onClose)
  return <dialog {...dialog} aria-label="Окно" />
}

/**
 * Отдаёт запоздавшие close в слоевом эффекте сразу после открытия: проп open уже true,
 * а showModal() (обычный эффект) ещё не вызван — так бывает, когда событие close
 * успевает прийти между отрисовкой и обычными эффектами.
 */
function DeliverOnOpen({ open }: { open: boolean }) {
  useLayoutEffect(() => {
    if (open) deliverCloses()
  }, [open])
  return null
}

function setup(withProbe = false) {
  const onClose = vi.fn()
  const view = (open: boolean) => (
    <>
      <TestDialog open={open} onClose={onClose} />
      {withProbe && <DeliverOnOpen open={open} />}
    </>
  )
  const result = render(view(true))
  const dialog = result.getByRole('dialog', { hidden: true }) as HTMLDialogElement
  return { onClose, dialog, rerender: (open: boolean) => result.rerender(view(open)) }
}

describe('useModalDialog', () => {
  it('ignores a late close from the previous closing when it arrives before showModal', () => {
    const { onClose, dialog, rerender } = setup(true)
    rerender(false)
    expect(dialog.open).toBe(false)
    rerender(true)
    expect(onClose).not.toHaveBeenCalled()
    expect(dialog.open).toBe(true)
  })

  it('ignores a late close from the previous closing when the dialog is open again', () => {
    const { onClose, dialog, rerender } = setup()
    rerender(false)
    rerender(true)
    act(() => deliverCloses())
    expect(onClose).not.toHaveBeenCalled()
    expect(dialog.open).toBe(true)
  })

  it('ignores every late close after several quick close-open cycles', () => {
    const { onClose, dialog, rerender } = setup()
    for (let i = 0; i < 3; i += 1) {
      rerender(false)
      rerender(true)
    }
    act(() => deliverCloses())
    expect(onClose).not.toHaveBeenCalled()
    expect(dialog.open).toBe(true)
  })

  it('reports a close made by the browser and reopens while open stays true', () => {
    vi.useFakeTimers()
    const { onClose, dialog } = setup()
    act(() => {
      browserCloses(dialog)
      deliverCloses()
    })
    expect(onClose).toHaveBeenCalledTimes(1)
    act(() => vi.runAllTimers())
    expect(dialog.open).toBe(true)
  })

  it('reports a browser close that follows a late close of the previous opening', () => {
    const { onClose, dialog, rerender } = setup()
    rerender(false)
    rerender(true)
    act(() => {
      browserCloses(dialog)
      deliverCloses()
    })
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})
