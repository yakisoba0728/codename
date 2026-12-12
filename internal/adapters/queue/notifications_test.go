package queue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/riverqueue/river"
)

func TestNotificationJobWaitsForPersistedRetry(t *testing.T) {
	job := &river.Job[notificationDelivery]{Args: notificationDelivery{OrgID: ports.ID{1}, OutboxID: ports.ID{2}}}
	worker := notificationWorker{deliver: func(_ context.Context, ref ports.DispatchRef) (time.Duration, error) {
		if ref.OrganizationID != job.Args.OrgID || ref.OutboxID != job.Args.OutboxID {
			t.Fatal("incorrect outbox reference")
		}
		return time.Minute, nil
	}}
	var snooze *river.JobSnoozeError
	if err := worker.Work(t.Context(), job); !errors.As(err, &snooze) || snooze.Duration != time.Minute {
		t.Fatalf("unexpected delay: %v", err)
	}
	worker.deliver = func(context.Context, ports.DispatchRef) (time.Duration, error) {
		return 0, errors.New("private database failure")
	}
	if err := worker.Work(t.Context(), job); !errors.Is(err, errcode.PLATFORM001) {
		t.Fatalf("unexpected River error: %v", err)
	}
}
