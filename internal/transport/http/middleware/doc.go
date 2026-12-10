// Package middleware — middleware сервиса поверх штатных из инфраструктуры
// (Recoverer, RequestID, RealIP, access-лог):
//   - сессия: токен из cookie → пользователь в контексте запроса, иначе 401;
//   - проверка Origin на изменяющих запросах и при открытии WebSocket (защита от CSRF
//     вместе с SameSite=Lax), эталон — PUBLIC_URL.
//
// Заглушка: пакет наполняется на этапе 1 PLAN.md.
package middleware
