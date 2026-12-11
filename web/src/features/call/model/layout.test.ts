import { describe, expect, it } from 'vitest'
import { chooseGridLayout, GRID_MAX_WIDTH, TILE_MIN_HEIGHT, TILE_MIN_WIDTH } from './layout'

// Раскладка сетки плиток: DESIGN.md §1.4, §2.3
describe('chooseGridLayout', () => {
  const desktop = { width: 1100, height: 700 }
  const phone = { width: 358, height: 640 }

  it.each([
    [1, [1]],
    [2, [2]],
    [3, [3]],
    [4, [2, 2]],
    [5, [3, 2]],
  ])('широкая область, %i участн.: %j', (count, rows) => {
    const layout = chooseGridLayout({ count, ...desktop })
    expect(layout.rows).toEqual(rows)
    expect(layout.compact).toBe(false)
    expect(layout.stretchLastRow).toBe(false)
  })

  it.each([
    [1, [1]],
    [2, [1, 1]],
    [3, [2, 1]],
    [4, [2, 2]],
    [5, [2, 2, 1]],
  ])('высокая область (телефон), %i участн.: %j', (count, rows) => {
    const layout = chooseGridLayout({ count, ...phone })
    expect(layout.rows).toEqual(rows)
    expect(layout.compact).toBe(false)
    // Неполный последний ряд на телефоне тянется на всю ширину
    expect(layout.stretchLastRow).toBe(true)
  })

  it('низкий экран: все плитки в один ряд', () => {
    const layout = chooseGridLayout({ count: 5, width: 760, height: 300, lowHeight: true })
    expect(layout.rows).toEqual([5])
  })

  it('плитка не меньше 140×105', () => {
    for (let count = 1; count <= 5; count++) {
      const layout = chooseGridLayout({ count, width: 600, height: 400 })
      if (!layout.compact) {
        expect(layout.cell.width).toBeGreaterThanOrEqual(TILE_MIN_WIDTH)
        expect(layout.cell.height).toBeGreaterThanOrEqual(TILE_MIN_HEIGHT)
      }
    }
  })

  it('места мало — компактные плитки с аватаром 48', () => {
    const layout = chooseGridLayout({ count: 5, width: 320, height: 200 })
    expect(layout.compact).toBe(true)
    expect(layout.avatarSize).toBe(48)
    expect(layout.rows.reduce((sum, n) => sum + n, 0)).toBe(5)
  })

  it('ширина сетки не больше 1280', () => {
    const layout = chooseGridLayout({ count: 1, width: 2400, height: 900 })
    expect(layout.cell.width).toBeLessThanOrEqual(GRID_MAX_WIDTH)
  })

  it('крупный аватар в больших плитках, меньший — в маленьких', () => {
    expect(chooseGridLayout({ count: 2, ...desktop }).avatarSize).toBe(96)
    expect(chooseGridLayout({ count: 5, width: 560, height: 380 }).avatarSize).toBe(72)
  })
})
