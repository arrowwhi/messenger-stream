package schematest_test

import (
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
)

// Проверка самой обвязки: схемы действительно применяются, включая форматы и
// additionalProperties: false, иначе зелёные контрактные тесты ничего не значат.
func TestHarnessRejectsInvalid(t *testing.T) {
	valid := `{"id":1,"login":"anna","name":"Анна"}`
	schematest.ValidateJSON(t, "schemas/User.yaml", []byte(valid))

	invalid := map[string]string{
		"extra field":   `{"id":1,"login":"anna","name":"Анна","email":"a@b.org"}`,
		"missing field": `{"id":1,"login":"anna"}`,
		"bad login":     `{"id":1,"login":"Anna!","name":"Анна"}`,
		"wrong type":    `{"id":"1","login":"anna","name":"Анна"}`,
	}
	for name, raw := range invalid {
		if schematest.Check(t, "schemas/User.yaml", []byte(raw)) == nil {
			t.Errorf("%s: schema accepted %s", name, raw)
		}
	}

	// Форматы проверяются: uuid и date-time.
	badFormats := []string{
		`{"type":"call.leave","payload":{"call_id":"not-a-uuid"}}`,
		`{"type":"call.ring","payload":{"call_id":"0d8b8c1e-3f7a-4c2b-9e61-5a0f6c7d8e90","chat_id":1,` +
			`"from":{"id":1,"login":"anna","name":"Анна"},"expires_at":"вчера"}}`,
	}
	refs := []string{"ws/protocol.yaml#/definitions/ClientCallLeave", "ws/protocol.yaml#/definitions/ServerCallRing"}
	for i, raw := range badFormats {
		if schematest.Check(t, refs[i], []byte(raw)) == nil {
			t.Errorf("%s accepted invalid format: %s", refs[i], raw)
		}
	}

	// Кадр одного типа не проходит схему другого.
	if schematest.Check(t, "ws/protocol.yaml#/definitions/ServerPong", []byte(`{"type":"ping","payload":{}}`)) == nil {
		t.Error("ServerPong accepted a ping frame")
	}
}
