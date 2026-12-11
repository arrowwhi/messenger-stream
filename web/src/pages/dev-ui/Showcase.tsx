import type { ReactNode } from 'react'
import styles from './DevUi.module.css'

// Строительные блоки витрины: раздел, карточка компонента, подписанный пример.

export function Section({
  id,
  title,
  children,
}: {
  id: string
  title: string
  children: ReactNode
}) {
  return (
    <section id={id} className={styles.section} aria-labelledby={`${id}-title`}>
      <h2 id={`${id}-title`} className={styles.sectionTitle}>
        {title}
      </h2>
      {children}
    </section>
  )
}

export function Demo({
  title,
  note,
  children,
}: {
  title: string
  note?: string
  children: ReactNode
}) {
  return (
    <div className={styles.demo}>
      <h3 className={styles.demoTitle}>{title}</h3>
      {note && <p className={styles.demoNote}>{note}</p>}
      <div className={styles.demoBody}>{children}</div>
    </div>
  )
}

export function Row({ children, label }: { children: ReactNode; label?: string }) {
  return (
    <div className={styles.rowWrap}>
      {label && <span className={styles.rowLabel}>{label}</span>}
      <div className={styles.row}>{children}</div>
    </div>
  )
}

export function Item({
  label,
  children,
  wide,
}: {
  label: string
  children: ReactNode
  wide?: boolean
}) {
  return (
    <div className={wide ? `${styles.item} ${styles.itemWide}` : styles.item}>
      <div className={styles.itemBody}>{children}</div>
      <span className={styles.itemLabel}>{label}</span>
    </div>
  )
}
