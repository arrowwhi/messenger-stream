/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Название продукта (web/.env). Читается в shared/config/brand.ts и в <title> index.html. */
  readonly VITE_APP_NAME?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
