package bootstrap

import (
	"context"
	"log/slog"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/log"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// backupScheduleInterval is how often each API process looks for due daily backups. Slots
// fall on an hourly grid, so a pass every minute starts a due backup within a minute.
const backupScheduleInterval = time.Minute

type dailyBackupScheduler interface {
	ScheduleDailyBackups(context.Context, ports.ID, ports.Principal, ports.IDSource) ([]postgres.ScheduledBackup, error)
}

// startBackupScheduler admits due daily backups as the installation's system subject. Every
// API process runs it. The store admits each slot once, so passes on several processes or
// after a restart do not start a second backup for the same slot.
func startBackupScheduler(ctx context.Context, store *postgres.Store, installation work.ID, logger *log.Logger) func() {
	if store == nil || installation == (work.ID{}) {
		return func() {}
	}
	return runBackupScheduler(ctx, store, installation, logger, backupScheduleInterval)
}

func runBackupScheduler(ctx context.Context, store dailyBackupScheduler, installation work.ID, logger *log.Logger, interval time.Duration) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		actor, err := model.NewSubject(model.SubjectID(installation), model.SubjectSystem)
		if err != nil {
			logger.Write(ctx, slog.LevelError, "backup schedule", log.Fields{Component: "api", Phase: "invalid", ErrorCode: errcode.Of(err)})
			return
		}
		reported := backupScheduleReports{}
		for {
			results, err := store.ScheduleDailyBackups(ctx, installation, actor, id.Random{})
			if ctx.Err() != nil {
				return
			}
			reported.log(ctx, logger, results, err)
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// backupScheduleReports logs a blocked policy or a failing pass when its code changes, not
// on every pass, and logs each admitted backup.
type backupScheduleReports struct {
	blocked map[work.ID]errcode.Code
	failed  *errcode.Code
}

func (r *backupScheduleReports) log(ctx context.Context, logger *log.Logger, results []postgres.ScheduledBackup, err error) {
	if err != nil {
		code := errcode.Of(err)
		if r.failed == nil || *r.failed != code {
			logger.Write(ctx, slog.LevelWarn, "backup schedule", log.Fields{Component: "api", Phase: "failed", ErrorCode: code})
		}
		r.failed = &code
	} else {
		r.failed = nil
	}
	blocked := make(map[work.ID]errcode.Code, len(r.blocked))
	for _, result := range results {
		switch {
		case result.Operation != (work.ID{}):
			logger.Write(ctx, slog.LevelInfo, "backup schedule", log.Fields{Component: "api", Phase: "admitted",
				OperationID: result.Operation.String(), TargetID: result.Policy.String()})
		case result.Blocked != "":
			if r.blocked[result.Policy] != result.Blocked {
				logger.Write(ctx, slog.LevelWarn, "backup schedule", log.Fields{Component: "api", Phase: "blocked",
					TargetID: result.Policy.String(), ErrorCode: result.Blocked})
			}
			blocked[result.Policy] = result.Blocked
		}
	}
	if err != nil {
		// A failed pass may not have reached every policy; keep what it did not see.
		for policy, code := range r.blocked {
			if _, seen := blocked[policy]; !seen {
				blocked[policy] = code
			}
		}
	}
	r.blocked = blocked
}
