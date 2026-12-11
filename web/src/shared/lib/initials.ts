/**
 * Инициалы для аватара: первые буквы первых двух слов («Анна Смирнова» → «АС»,
 * «Поход на выходных» → «ПН»), для одного слова — одна буква. Слова не с буквы или
 * цифры пропускаются: «Катя (гость)» → «К». max — сколько букв оставить (для
 * маленьких аватаров — одну).
 */
export function initials(name: string, max: 1 | 2 = 2): string {
  const letters = name
    .trim()
    .split(/\s+/)
    .filter((word) => /^[\p{L}\p{N}]/u.test(word))
    .slice(0, max)
    .map((word) => Array.from(word)[0] ?? '')
    .join('')
  return letters.toLocaleUpperCase('ru') || '?'
}
