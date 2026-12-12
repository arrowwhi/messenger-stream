import { rmSync } from 'node:fs'
import { reuseStand, stand } from './stand'

/** После прогона: стенд вниз (если поднимал globalSetup), папка прогона с паролями — удалить. */
export default async function globalTeardown(): Promise<void> {
  const dir = process.env.E2E_RUN_DIR
  if (dir) rmSync(dir, { recursive: true, force: true })
  if (!reuseStand()) stand('down')
}
