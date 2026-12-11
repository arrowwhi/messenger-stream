// Package dto — структуры запросов и ответов REST API и серверный интерфейс chi.
//
// Всё в api.gen.go сгенерировано oapi-codegen из api/openapi.yaml (make gen-go,
// конфиг api/oapi-codegen.yaml) — руками не править. Генерируются:
//   - модели (в том числе общие с WebSocket: Message, Chat, CallSummary, CallPeer…);
//   - StrictServerInterface — по методу на operationId с типизированными
//     ответами (Register201JSONResponse, SendMessage200JSONResponse…);
//   - NewStrictHandler и HandlerWithOptions — обёртка strict-интерфейса в
//     net/http и регистрация маршрутов на chi.
//
// Интерфейс пока не реализован и к роутеру не подключён: обработчики появятся
// с этапа 1 PLAN.md. Доменные модели наружу не отдаются — их переводит в dto
// пакет converter.
package dto
