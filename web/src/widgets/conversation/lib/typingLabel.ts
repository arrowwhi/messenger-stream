import { membersLabel } from './membersLabel'

/**
 * Текст «печатает…» (DESIGN.md §2.2): «Анна печатает…», «Анна и Олег печатают…»,
 * «Печатают 3 участника» (с трёх — числом, с согласованием: «Печатает 21 участник»).
 * Пустой список — пустая строка.
 */
export function typingLabel(names: readonly string[]): string {
  const [first, second] = names
  if (names.length === 0 || first === undefined) return ''
  if (names.length === 1) return `${first} печатает…`
  if (names.length === 2) return `${first} и ${second} печатают…`
  const n = names.length
  const singular = n % 10 === 1 && n % 100 !== 11
  return `${singular ? 'Печатает' : 'Печатают'} ${membersLabel(n)}`
}
