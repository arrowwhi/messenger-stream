// Package user — доменная модель доступа: пользователь (логин, имя, необязательный
// email, хеш пароля), сессия (хеш токена, срок жизни) и одноразовый инвайт.
//
// Здесь же чистые правила без I/O: нормализация и проверка логина, имени,
// email и пароля, лимиты (срок сессии, число активных инвайтов). Контракт API —
// api/openapi.yaml, схема хранения — migrations/00002_schema.sql.
//
// errors.go — доменные ошибки сценариев (ErrLoginTaken, ErrInviteInvalid…) и
// ValidationError с ошибками по полям; ports.go — порты хранилищ (пользователи,
// сессии, инвайты), Transactor и PasswordHasher. Их потребитель — usecase auth,
// реализации — repository/postgres и pkg/password.
// Только стандартная библиотека, без тегов json/db.
package user
