import { DEFAULT_APP_NAME } from './defaultAppName'

// Название продукта. Задаётся в web/.env (VITE_APP_NAME) и подставляется при сборке;
// тот же параметр попадает в <title> index.html. Без web/.env — DEFAULT_APP_NAME
// (vite.config.ts подставляет его и в <title>).
export const APP_NAME: string = import.meta.env.VITE_APP_NAME || DEFAULT_APP_NAME
