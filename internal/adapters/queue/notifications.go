package queue

import (
	"context"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

const notificationQueue = "notifications"

type NotificationHandler func(context.Context, ports.DispatchRef) (time.Duration, error)

type notificationDelivery struct {
	OrgID    ports.ID `json:"org_id"`
	OutboxID ports.ID `json:"outbox_id"`
}

func (notificationDelivery) Kind() string { return "operation.notification" }

func (r *River) enqueueNotification(ctx context.Context, tx pgx.Tx, ref ports.DispatchRef) error {
	_, err := r.publisher.InsertTx(ctx, tx, notificationDelivery{OrgID: ref.OrganizationID, OutboxID: ref.OutboxID},
		&river.InsertOpts{Queue: notificationQueue, MaxAttempts: maxAttempts, UniqueOpts: river.UniqueOpts{
			ByArgs: true, ByState: append(rivertype.UniqueOptsByStateDefault(), rivertype.JobStateCancelled, rivertype.JobStateDiscarded),
		}})
	return err
}

type notificationWorker struct {
	river.WorkerDefaults[notificationDelivery]
	deliver NotificationHandler
}

func (w notificationWorker) Work(ctx context.Context, job *river.Job[notificationDelivery]) error {
	if err := ctx.Err(); err != nil {
		return workerError(ctx, err)
	}
	delay, err := w.deliver(ctx, ports.DispatchRef{OrganizationID: job.Args.OrgID, OutboxID: job.Args.OutboxID})
	if err != nil {
		return workerError(ctx, err)
	}
	if delay < 0 {
		return errcode.WORK001
	}
	if delay > 0 {
		return river.JobSnooze(delay)
	}
	return nil
}
