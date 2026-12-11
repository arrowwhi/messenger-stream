// Package converter — мапперы domain → dto для REST API (типы dto сгенерированы
// из api/openapi.yaml). Чистые функции без зависимостей, поэтому легко
// покрываются тестами; тесты дополнительно сверяют JSON результата со схемами
// api/schemas/*.yaml.
//
// Общие с WebSocket модели (Message, Chat, CallSummary, CallPeer, GuestLink)
// переводятся здесь же — их использует и transport/ws/converter.
//
// Правила: обязательные массивы никогда не nil (в JSON — [], а не null);
// необязательные значения домена (пустая строка, 0, nil) становятся null.
package converter
