// Название продукта. Задаётся в web/.env (VITE_APP_NAME) и подставляется при сборке;
// тот же параметр попадает в <title> index.html. Значение по умолчанию — на случай
// сборки без web/.env.
export const APP_NAME: string = import.meta.env.VITE_APP_NAME || 'Stream'
