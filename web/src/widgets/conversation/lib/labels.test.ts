import { describe, expect, it } from 'vitest'
import { groupSubtitle, membersLabel } from './membersLabel'
import { typingLabel } from './typingLabel'

describe('membersLabel', () => {
  it('склоняет по числу', () => {
    expect(membersLabel(1)).toBe('1 участник')
    expect(membersLabel(3)).toBe('3 участника')
    expect(membersLabel(5)).toBe('5 участников')
    expect(membersLabel(11)).toBe('11 участников')
    expect(membersLabel(12)).toBe('12 участников')
    expect(membersLabel(21)).toBe('21 участник')
    expect(membersLabel(22)).toBe('22 участника')
  })
})

describe('typingLabel', () => {
  it('один, двое, трое и больше', () => {
    expect(typingLabel([])).toBe('')
    expect(typingLabel(['Анна'])).toBe('Анна печатает…')
    expect(typingLabel(['Анна', 'Олег'])).toBe('Анна и Олег печатают…')
    expect(typingLabel(['А', 'Б', 'В'])).toBe('Печатают 3 участника')
    expect(typingLabel(Array(5).fill('А'))).toBe('Печатают 5 участников')
    expect(typingLabel(Array(21).fill('А'))).toBe('Печатает 21 участник')
  })
})

describe('groupSubtitle', () => {
  it('добавляет «N в сети», при нуле — только участники', () => {
    expect(groupSubtitle(5, 2)).toBe('5 участников, 2 в сети')
    expect(groupSubtitle(3, 1)).toBe('3 участника, 1 в сети')
    expect(groupSubtitle(5, 0)).toBe('5 участников')
  })
})
