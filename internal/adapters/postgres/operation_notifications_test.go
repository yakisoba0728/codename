package postgres

import (
	"testing"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestNotificationSettlementPreservesBackoffAndFailureCode(t *testing.T) {
	for _, tc := range []struct {
		attempt              int32
		result               NotificationResult
		wantStatus, wantCode string
		delay                int32
	}{
		{1, NotificationResult{Outcome: runtime.OutcomeRejected, Retry: true, FailureCode: "http-503"}, "failed", "http-503", 10},
		{2, NotificationResult{Outcome: runtime.OutcomeUnknown, Retry: true, FailureCode: "timeout"}, "failed", "timeout", 60},
		{3, NotificationResult{Outcome: runtime.OutcomeUnknown, Retry: true, FailureCode: "network"}, "failed", "network", 0},
		{1, NotificationResult{Outcome: runtime.OutcomeRejected, FailureCode: "http-401"}, "failed", "http-401", 0},
		{2, NotificationResult{Outcome: runtime.OutcomeObserved}, "delivered", "", 0},
	} {
		claim := OperationNotification{Organization: ports.ID{1}, Delivery: ports.ID{2}, Attempt: tc.attempt}
		got := notificationSettlement(claim, tc.result)
		if got.Outcome != tc.wantStatus || got.FailureCode != tc.wantCode || got.DelaySeconds != tc.delay ||
			got.OrgID.Bytes != claim.Organization || got.ID.Bytes != claim.Delivery {
			t.Errorf("attempt %+v settled as %+v", tc, got)
		}
	}
}

func TestNotificationHistoryUsesLatestAttemptAndDistinctRetryTimes(t *testing.T) {
	start := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	at := func(s int) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: start.Add(time.Duration(s) * time.Second), Valid: true}
	}
	rows := []sqlgen.ReadNotificationDeliveryHistoryRow{
		{EventID: postgresID(ports.ID{1}), EventType: "example.codename.deployment.failed", Attempt: 2, CreatedAt: at(9), Outcome: "failed", FailureCode: "http-503", NextRetryAt: at(69)},
		{EventID: postgresID(ports.ID{2}), EventType: "example.codename.backup.failed", Attempt: 1, CreatedAt: at(5), Outcome: "failed", FailureCode: "timeout", NextRetryAt: at(15)},
		{EventID: postgresID(ports.ID{1}), EventType: "example.codename.deployment.failed", Attempt: 1, CreatedAt: at(0), Outcome: "failed", FailureCode: "network"},
	}
	channel := ports.EdgeNotification{Outcome: "pending"}
	setNotificationHistory(&channel, rows)
	got := channel.RecentDeliveries
	if channel.Outcome != "failed" || channel.LastDelivery == nil || !channel.LastDelivery.Equal(at(9).Time) || len(got) != 3 ||
		got[0].EventID != got[2].EventID || got[0].Attempt != 2 || got[0].FailureCode != "http-503" || got[0].NextRetryAt == nil ||
		!got[0].NextRetryAt.Equal(at(69).Time) || got[1].NextRetryAt == nil || !got[1].NextRetryAt.Equal(at(15).Time) ||
		got[2].NextRetryAt != nil {
		t.Fatalf("channel history = %+v", channel)
	}
}

func TestNextNotificationAttempt(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	at := func(offset time.Duration) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: now.Add(offset), Valid: true}
	}
	var none pgtype.Timestamptz
	for _, tc := range []struct {
		name           string
		attempt        int32
		outcome        string
		retryAt        pgtype.Timestamptz
		active, locked bool
		want           notificationAttempt
	}{
		{"first", 0, "", none, true, false, notificationAttempt{attempt: 1}},
		{"locked before first", 0, "", none, true, true, notificationAttempt{delay: time.Minute}},
		{"disabled before first", 0, "", none, false, true, notificationAttempt{}},
		{"completed during lock", 1, "delivered", none, true, true, notificationAttempt{}},
		{"permanent failure", 1, "failed", none, true, false, notificationAttempt{}},
		{"backoff", 1, "failed", at(3 * time.Second), true, false, notificationAttempt{delay: 3 * time.Second}},
		{"disabled during backoff", 1, "failed", at(time.Second), false, false, notificationAttempt{}},
		{"backoff elapsed", 1, "failed", at(0), true, false, notificationAttempt{attempt: 2}},
		{"live final lease", 3, "pending", at(time.Second), true, false, notificationAttempt{delay: time.Second}},
		{"disabled with live lease", 1, "pending", at(time.Second), false, false, notificationAttempt{delay: time.Second}},
		{"disabled after crash", 1, "pending", at(0), false, true, notificationAttempt{expire: true}},
		{"locked after crash", 2, "pending", at(-time.Second), true, true, notificationAttempt{delay: time.Minute}},
		{"unlocked after crash", 2, "pending", at(-time.Second), true, false, notificationAttempt{attempt: 3, expire: true}},
		{"last attempt crashed", 3, "pending", at(0), true, true, notificationAttempt{expire: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			last := sqlgen.LastOperationNotificationRow{Attempt: tc.attempt, Outcome: tc.outcome, RetryAt: tc.retryAt, DbNow: at(0)}
			if got := nextNotificationAttempt(last, tc.active, tc.locked); got != tc.want {
				t.Fatalf("next attempt = %+v, want %+v", got, tc.want)
			}
		})
	}
}
