package postgres

import (
	"context"
	"errors"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
)

const ErrBuildPoolBusy leaseDelay = "all approved build pool slots are busy"

// WithBuildPoolSlot shares the configured capacity across worker processes.
func (s *Store) WithBuildPoolSlot(ctx context.Context, job ports.SupplyJob, run func(context.Context) error) error {
	source, org := job.Source.Git, job.Ref.Organization
	if source == nil ||
		source.Pool == (work.ID{}) || job.Scope.InstallationID != s.installation ||
		job.Scope.OrganizationID != org || run == nil {
		return errcode.REQ006
	}
	capacity := source.MaxConcurrent
	if capacity < 1 || capacity > 32 {
		return errcode.REQ006
	}
	poolCapacity := int32(capacity)
	pool := s.QueuePool()
	if pool == nil || org == (work.ID{}) || job.Ref.Operation == (ports.OperationID{}) {
		return ErrTenantScope
	}
	// Detach a role-checked connection before taking session locks. A build may
	// wait for minutes. Keep neither a transaction nor a worker pool slot open.
	pooled, err := pool.Acquire(ctx)
	if err != nil {
		return databaseError("could not open build slot session", err)
	}
	conn := pooled.Hijack()
	defer closeBuildSlot(ctx, conn)
	var ownsBuild bool
	err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('codename/runbuild/' || $1::uuid::text, 0))`,
		rowID(job)).Scan(&ownsBuild)
	if err != nil {
		return databaseError("could not serialize build delivery", err)
	}
	if !ownsBuild {
		return ErrBuildPoolBusy
	}
	_, err = sqlgen.New(conn).TakeBuildPoolSlot(ctx, sqlgen.TakeBuildPoolSlotParams{
		Pool: org.String() + "/" + source.Pool.String(), Capacity: poolCapacity,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBuildPoolBusy
	}
	if err != nil {
		return databaseError("could not acquire a build pool slot", err)
	}
	return runWithBuildSession(ctx, conn, run)
}

func closeBuildSlot(ctx context.Context, conn *pgx.Conn) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// Session shutdown also releases locks if explicit cleanup is interrupted.
	_, _ = conn.Exec(cleanup, "SELECT pg_catalog.pg_advisory_unlock_all()")
	_ = conn.Close(cleanup)
}

// Only the monitor touches the session while the builder is running. Join it
// before releasing the locks, including when the callback panics.
func runWithBuildSession(ctx context.Context, conn *pgx.Conn, run func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	active, cancel := context.WithCancelCause(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-active.Done():
				return
			case <-tick.C:
				probe, end := context.WithTimeout(active, 5*time.Second)
				err := conn.Ping(probe)
				end()
				if err != nil {
					cancel(databaseError("lost build slot session", err))
					return
				}
			}
		}
	}()
	defer func() { cancel(nil); <-stopped }()
	err := run(active)
	if cause := context.Cause(active); cause != nil && (err == nil || errors.Is(err, context.Canceled)) {
		return cause
	}
	return err
}
