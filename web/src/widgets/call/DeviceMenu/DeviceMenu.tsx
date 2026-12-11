import { useEffect, useRef, type KeyboardEvent, type RefObject } from 'react'
import {
  useCallActions,
  useCallSnapshot,
  useCallUi,
  type MediaDeviceOption,
} from '@/features/call/model'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { Icon, Modal, Popover } from '@/shared/ui'
import styles from './DeviceMenu.module.css'
import { useMountedOpen } from '../lib/useMountedOpen'

export interface DeviceMenuProps {
  /** Капсула «микрофон + шеврон»: над ней открывается поповер. */
  anchorRef: RefObject<HTMLElement | null>
  /** Шеврон: на него возвращается фокус после закрытия. */
  triggerRef: RefObject<HTMLButtonElement | null>
}

/**
 * Меню устройств (E3): разделы «Микрофон» и «Динамики», выбранное — с галочкой.
 * Десктоп — поповер над шевроном, мобильный — нижний лист. Открытие — useCallUi.deviceMenuOpen.
 */
export function DeviceMenu({ anchorRef, triggerRef }: DeviceMenuProps) {
  const open = useCallUi((s) => s.deviceMenuOpen)
  const setOpen = useCallUi((s) => s.setDeviceMenuOpen)
  const isMobile = useIsMobile()
  const sheetOpen = useMountedOpen(open)

  const close = (returnFocus: boolean) => {
    setOpen(false)
    if (returnFocus) triggerRef.current?.focus()
  }

  if (isMobile) {
    return (
      <Modal open={sheetOpen} onClose={() => setOpen(false)} title="Устройства" mobile="sheet">
        <DeviceList onDone={() => setOpen(false)} />
      </Modal>
    )
  }

  return (
    <Popover
      anchorRef={anchorRef}
      open={open}
      onClose={(reason) => close(reason === 'escape')}
      placement="top-start"
      className={styles.popover}
    >
      <DeviceList onDone={() => close(true)} />
    </Popover>
  )
}

const items = (root: HTMLElement | null) =>
  Array.from(root?.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]') ?? [])

function DeviceList({ onDone }: { onDone: () => void }) {
  const actions = useCallActions()
  const mic = useCallSnapshot((s) => s.mic)
  const speaker = useCallSnapshot((s) => s.speaker)
  const ref = useRef<HTMLDivElement>(null)

  // При открытии фокус — на выбранный пункт (или первый)
  useEffect(() => {
    const all = items(ref.current)
    ;(all.find((el) => el.getAttribute('aria-checked') === 'true') ?? all[0])?.focus()
  }, [])

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const all = items(ref.current)
    const index = all.indexOf(document.activeElement as HTMLButtonElement)
    const last = all.length - 1
    let next: number | null = null
    if (event.key === 'ArrowDown') next = index >= last ? 0 : index + 1
    if (event.key === 'ArrowUp') next = index <= 0 ? last : index - 1
    if (event.key === 'Home') next = 0
    if (event.key === 'End') next = last
    if (next === null) return
    event.preventDefault()
    all[next]?.focus()
  }

  return (
    <div
      ref={ref}
      role="menu"
      aria-label="Устройства"
      className={styles.menu}
      onKeyDown={onKeyDown}
    >
      <Section
        title="Микрофон"
        devices={mic.devices}
        selectedId={mic.selectedId}
        empty="Микрофон не найден. Подключите устройство"
        onSelect={(id) => {
          actions.selectMic(id)
          onDone()
        }}
      />
      <div role="separator" className={styles.separator} />
      {speaker.supported ? (
        <Section
          title="Динамики"
          devices={speaker.devices}
          selectedId={speaker.selectedId}
          empty="Динамики не найдены"
          onSelect={(id) => {
            actions.selectSpeaker(id)
            onDone()
          }}
        />
      ) : (
        <div role="group" aria-label="Динамики" className={styles.section}>
          <span className={styles.sectionTitle} aria-hidden="true">
            Динамики
          </span>
          <p className={styles.note}>Выбор динамика недоступен в этом браузере</p>
        </div>
      )}
    </div>
  )
}

interface SectionProps {
  title: string
  devices: MediaDeviceOption[]
  selectedId: string | null
  empty: string
  onSelect: (id: string) => void
}

function Section({ title, devices, selectedId, empty, onSelect }: SectionProps) {
  return (
    <div role="group" aria-label={title} className={styles.section}>
      <span className={styles.sectionTitle} aria-hidden="true">
        {title}
      </span>
      {devices.length === 0 && <p className={styles.note}>{empty}</p>}
      {devices.map((device) => {
        const checked = device.id === selectedId
        return (
          <button
            key={device.id}
            type="button"
            role="menuitemradio"
            aria-checked={checked}
            tabIndex={-1}
            className={styles.item}
            onClick={() => onSelect(device.id)}
          >
            <span className={styles.label}>{device.label || 'Устройство без названия'}</span>
            {checked && <Icon name="check" size={16} className={styles.check} />}
          </button>
        )
      })}
    </div>
  )
}
