import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { Link } from 'react-router'
import { cx } from '@/shared/lib/cx'
import type { PreviewState } from '../types'
import styles from './TextLink.module.css'

type Common = Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href' | 'children'> & {
  children: ReactNode
  'data-preview'?: PreviewState
}

/** to — переход внутри приложения (react-router), href — внешняя или обычная ссылка. */
export type TextLinkProps = Common & ({ to: string; href?: never } | { href: string; to?: never })

/** Текстовая ссылка цветом accent/text. */
export function TextLink({ to, href, className, children, ...rest }: TextLinkProps) {
  const cls = cx(styles.link, className)
  if (to !== undefined) {
    return (
      <Link to={to} className={cls} {...rest}>
        {children}
      </Link>
    )
  }
  return (
    <a href={href} className={cls} {...rest}>
      {children}
    </a>
  )
}
