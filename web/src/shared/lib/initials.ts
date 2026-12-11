/**
 * Инициалы для аватара: первые буквы первых двух слов («Анна Смирнова» → «АС»,
 * «Поход на выходных» → «ПН»), для одного слова — одна буква. max — сколько букв
 * оставить (для маленьких аватаров — одну).
 */
export function initials(name: string, max: 1 | 2 = 2): string {
  const words = name.trim().split(/\s+/).filter(Boolean)
  const letters = words
    .slice(0, max)
    .map((word) => Array.from(word)[0] ?? '')
    .join('')
  return letters.toLocaleUpperCase('ru') || '?'
}
