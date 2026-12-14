package postgres

import (
	"testing"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/jackc/pgx/v5/pgtype"
)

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
