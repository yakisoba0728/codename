package rest

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/ports"
)

func TestNotificationSummaryKeepsLegacyFieldsAndBoundsHistory(t *testing.T) {
	at := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	row := ports.EdgeNotification{
		EdgeMetadata: ports.EdgeMetadata{ID: ports.ID{1}, Name: "ops", Generation: 8}, Enabled: true,
		EventTypes: []string{"example.codename.deployment.failed"}, LastDelivery: &at, Outcome: "failed",
	}
	prior, err := notificationView(row)
	if err != nil || prior.RecentDeliveries != nil || *prior.LastDeliveryStatus != "failed" || *prior.LastDeliveryAt != at {
		t.Fatalf("legacy channel = %+v, %v", prior, err)
	}
	next := at.Add(10 * time.Second)
	for i := 0; i < 12; i++ {
		row.RecentDeliveries = append(row.RecentDeliveries, ports.NotificationDeliveryAttempt{
			EventID: ports.ID{byte(i + 1)}, EventType: row.EventTypes[0], Attempt: 1,
			AttemptedAt: at.Add(-time.Duration(i) * time.Minute), Status: "failed", FailureCode: "http-503", NextRetryAt: &next,
		})
	}
	row.RecentDeliveries[0].OperationID = ports.ID{54}
	row.RecentDeliveries[1].Status = "pending"
	row.RecentDeliveries[1].FailureCode = ""
	row.RecentDeliveries[2].Status = "delivered"
	got, err := notificationView(row)
	if err != nil || got.RecentDeliveries == nil || len(*got.RecentDeliveries) != 10 || *got.Generation != 8 || *got.LastDeliveryStatus != *prior.LastDeliveryStatus {
		t.Fatalf("summary = %+v, %v", got, err)
	}
	history := *got.RecentDeliveries
	if history[0].OperationRef == nil || *history[0].OperationRef != [16]byte{54} || history[1].OperationRef != nil {
		t.Fatal("delivery history confused event and operation IDs")
	}
	if *history[0].FailureCode != "http-503" || *history[0].NextRetryAt != next || history[0].EventType != row.EventTypes[0] ||
		history[0].AttemptedAt != at || history[0].Attempt != 1 || history[9].EventId[0] != 10 ||
		history[1].NextRetryAt != nil || history[2].NextRetryAt != nil || history[2].FailureCode != nil {
		t.Fatalf("history = %+v", history)
	}
	row.Enabled = false
	disabled, err := notificationView(row)
	if err != nil || (*disabled.RecentDeliveries)[0].NextRetryAt != nil {
		t.Fatalf("disabled retry = %+v, %v", disabled, err)
	}
}
