/** «1 участник», «3 участника», «5 участников». */
export function membersCountText(n: number): string {
  const mod10 = n % 10
  const mod100 = n % 100
  let word = 'участников'
  if (mod10 === 1 && mod100 !== 11) word = 'участник'
  else if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) word = 'участника'
  return `${n}\u00a0${word}`
}
