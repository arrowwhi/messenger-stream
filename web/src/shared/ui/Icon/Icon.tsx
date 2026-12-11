import { ICONS, type IconName, type IconSize } from './icons'

export interface IconProps {
  name: IconName
  size?: IconSize
  /** Подпись для экранного диктора. Без неё иконка декоративная (aria-hidden). */
  label?: string
  className?: string
}

/** Иконка Lucide из реестра: контур толщиной 2, цвет — currentColor. */
export function Icon({ name, size = 20, label, className }: IconProps) {
  const Svg = ICONS[name]
  return (
    <Svg
      size={size}
      strokeWidth={2}
      absoluteStrokeWidth={false}
      color="currentColor"
      className={className}
      focusable="false"
      {...(label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
    />
  )
}
