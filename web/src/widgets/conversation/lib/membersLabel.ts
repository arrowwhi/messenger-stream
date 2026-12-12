/** «1 участник», «3 участника», «5 участников», «21 участник». */
export function membersLabel(count: number): string {
  const mod10 = count % 10
  const mod100 = count % 100
  let word = 'участников'
  if (mod10 === 1 && mod100 !== 11) word = 'участник'
  else if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) word = 'участника'
  return `${count} ${word}`
}

/**
 * Подпись группы в шапке: «5 участников, 2 в сети»; онлайн считается без себя, при нуле —
 * только число участников.
 */
export function groupSubtitle(memberCount: number, onlineCount: number): string {
  const members = membersLabel(memberCount)
  return onlineCount > 0 ? `${members}, ${onlineCount} в сети` : members
}
