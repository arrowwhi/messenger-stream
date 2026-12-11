/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Название продукта (web/.env). Читается в shared/config/brand.ts и в <title> index.html. */
  readonly VITE_APP_NAME?: string
  /** Звонки: '1' — включены (web/.env). Читается в shared/config/features.ts. */
  readonly VITE_CALLS_ENABLED?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
