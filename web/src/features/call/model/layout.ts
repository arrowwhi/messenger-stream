// Раскладка сетки плиток звонка (DESIGN.md §1.4, §2.3) — чистая функция от размеров
// области, чтобы её можно было проверить тестами.
//
// Широкая область (десктоп):   1; 2; 3 в ряд; 2+2; 3+2.
// Высокая область (телефон):   1; 1+1; 2+1; 2+2; 2+2+1 (последний ряд на всю ширину).
// Низкий экран (< 500 px):     все в один ряд.
// Плитка не меньше 140×105; если не помещается ни один вариант — компактные плитки
// (аватар 48 + имя) в несколько столбцов. Ширина сетки — не больше 1280 px.

export const TILE_MIN_WIDTH = 140
export const TILE_MIN_HEIGHT = 105
export const GRID_MAX_WIDTH = 1280
/** Высота и минимальная ширина компактной плитки. */
export const COMPACT_TILE_HEIGHT = 64
export const COMPACT_TILE_MIN_WIDTH = 160

export type TileAvatarSize = 96 | 72 | 48

export interface GridInput {
  count: number
  /** Размер области под сетку, px. */
  width: number
  height: number
  /** Низкий экран: окно ниже 500 px. */
  lowHeight?: boolean
  /** Зазор между плитками, px. */
  gap?: number
}

export interface GridLayout {
  /** Сколько плиток в каждом ряду, сверху вниз. */
  rows: number[]
  /** Неполный последний ряд тянется на всю ширину (иначе плитки той же ширины по центру). */
  stretchLastRow: boolean
  /** Компактные плитки: аватар 48 + имя в строку. */
  compact: boolean
  avatarSize: TileAvatarSize
  /** Размер обычной плитки (у неполного растянутого ряда — шире), px. */
  cell: { width: number; height: number }
}

const WIDE: Record<number, number[]> = { 1: [1], 2: [2], 3: [3], 4: [2, 2], 5: [3, 2] }
const TALL: Record<number, number[]> = { 1: [1], 2: [1, 1], 3: [2, 1], 4: [2, 2], 5: [2, 2, 1] }

function cellOf(rows: number[], width: number, height: number, gap: number) {
  const columns = Math.max(...rows)
  return {
    width: (width - gap * (columns - 1)) / columns,
    height: (height - gap * (rows.length - 1)) / rows.length,
  }
}

function fits(cell: { width: number; height: number }): boolean {
  return cell.width >= TILE_MIN_WIDTH && cell.height >= TILE_MIN_HEIGHT
}

function avatarFor(cell: { width: number; height: number }): TileAvatarSize {
  if (cell.width >= 200 && cell.height >= 220) return 96
  if (cell.width >= 150 && cell.height >= 150) return 72
  return 48
}

/** Сколько плиток в ряду, если разложить count плиток по columns столбцам. */
function split(count: number, columns: number): number[] {
  const rows: number[] = []
  for (let left = count; left > 0; left -= columns) rows.push(Math.min(columns, left))
  return rows
}

export function chooseGridLayout({
  count,
  width,
  height,
  lowHeight = false,
  gap = 12,
}: GridInput): GridLayout {
  const n = Math.min(Math.max(count, 1), 5)
  const w = Math.min(width, GRID_MAX_WIDTH)
  const tall = height > width

  const candidates: { rows: number[]; stretch: boolean }[] = lowHeight
    ? [{ rows: [n], stretch: false }]
    : tall
      ? [
          { rows: TALL[n]!, stretch: true },
          { rows: WIDE[n]!, stretch: false },
        ]
      : [
          { rows: WIDE[n]!, stretch: false },
          { rows: TALL[n]!, stretch: true },
        ]

  for (const candidate of candidates) {
    const cell = cellOf(candidate.rows, w, height, gap)
    if (fits(cell)) {
      return {
        rows: candidate.rows,
        stretchLastRow: candidate.stretch,
        compact: false,
        avatarSize: avatarFor(cell),
        cell,
      }
    }
  }

  // Места мало: компактные плитки в столько столбцов, сколько влезает
  const columns = Math.max(1, Math.min(n, Math.floor((w + gap) / (COMPACT_TILE_MIN_WIDTH + gap))))
  const rows = split(n, columns)
  return {
    rows,
    stretchLastRow: false,
    compact: true,
    avatarSize: 48,
    cell: { width: (w - gap * (columns - 1)) / columns, height: COMPACT_TILE_HEIGHT },
  }
}
