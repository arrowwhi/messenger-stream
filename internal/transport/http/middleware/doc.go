// Package middleware — middleware сервиса поверх штатных из инфраструктуры
// (Recoverer, RequestID, RealIP, access-лог):
//   - Session / RequireSession: токен из cookie stream_session → пользователь и
//     сессия в контексте запроса (UserFrom, SessionFrom), иначе 401; продлённая
//     сессия перевыставляет cookie. Публичные операции (security: [] в
//     api/openapi.yaml) перечислены в PublicOperations; операции, открытые и
//     гостю (guestBearer), — в GuestOperations: без сессии они принимают
//     «Authorization: Bearer <токен гостя>» через порт GuestAuthenticator
//     (гость в контексте — GuestFrom);
//   - Origin: проверка заголовка Origin на изменяющих запросах (защита от CSRF
//     вместе с SameSite=Lax), эталон — origin PUBLIC_URL, в dev без него — Host;
//   - RequireOrigin: та же проверка для любого метода — на /ws и /ws/guest до
//     апгрейда (403 origin_invalid);
//   - Cookies: сборка Set-Cookie сессии (HttpOnly, SameSite=Lax, Secure при https).
//
// Ошибки отдаются в едином формате контракта {"error": {"code", "message"}}.
package middleware
