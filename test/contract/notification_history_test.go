package contract_test

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestNotificationHistorySchema(t *testing.T) {
	doc := loadSpec(t)
	schema := doc.Components.Schemas["NotificationSummary"].Value
	check := func(value any, valid bool) {
		t.Helper()
		if err := doc.ValidateSchemaJSON(schema, value, openapi3.EnableJSONSchema2020()); (err == nil) != valid {
			t.Fatalf("valid=%v, err=%v, channel=%v", valid, err, value)
		}
	}
	const uid = "00000000-0000-4000-8000-000000000006"
	const event = "example.codename.deployment.failed"
	channel := map[string]any{"uid": uid, "name": "alerts", "eventTypes": []any{event}}
	check(channel, true)
	attempt := map[string]any{
		"eventId": uid, "eventType": event, "attempt": 1, "status": "failed",
		"attemptedAt": "2026-12-21T10:00:00Z", "nextRetryAt": "2026-12-21T10:00:10Z", "failureCode": "http-503",
	}
	var history []any
	for range 10 {
		history = append(history, attempt)
	}
	channel["recentDeliveries"] = history
	check(channel, true)
	channel["recentDeliveries"] = append(history, attempt)
	check(channel, false)
	channel["recentDeliveries"] = history[:1]
	for _, code := range []string{"http-429", "credential", "destination", "invalid-request", "timeout", "network", "lease-expired", "result-unknown"} {
		attempt["failureCode"] = code
		check(channel, true)
	}
	for _, code := range []string{"http-200", "http-999", "raw response", "https://receiver.test/?secret=example"} {
		attempt["failureCode"] = code
		check(channel, false)
	}
	delete(attempt, "failureCode")
	attempt["body"] = "private"
	check(channel, false)
}
