package queue

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"
)

const (
	schema        = "codename_queue"
	periodicQueue = "supply-periodic"
	maxAttempts   = 25
	defaultJobTTL = 22 * time.Minute
	defaultRescue = 23 * time.Minute
)

type RiverConfig struct {
	BackupOnly            bool
	ProvidersOnly         bool
	IncludeProviders      bool
	BackupHandler         ports.DispatchHandler
	NotificationHandler   NotificationHandler
	JobTimeout            time.Duration
	RescueStuckJobsAfter  time.Duration
	PollInterval          time.Duration
	Concurrency           int
	Logger                *slog.Logger
	ClassifyFailure       func(error) string
	RecordExecutorWait    func(context.Context, ports.DispatchNotice) (time.Duration, error)
	RetainWebhooks        func(context.Context) error
	ProcessWebhooks       func(context.Context) error
	PollGitHub            func(context.Context) error
	CollectRegistryImages func(context.Context) error
}

type River struct {
	config    RiverConfig
	driver    *riverpgxv5.Driver
	publisher *river.Client[pgx.Tx]
	binder    ports.TxBinder
}

var _ ports.Dispatcher = (*River)(nil)

type BinderFactory func(func(context.Context, pgx.Tx, ports.DispatchNotice) error) ports.TxBinder

func NewRiver(pool *pgxpool.Pool, bind BinderFactory, config RiverConfig) (*River, error) {
	if config.JobTimeout == 0 {
		config.JobTimeout = defaultJobTTL
	}
	if config.RescueStuckJobsAfter == 0 {
		config.RescueStuckJobsAfter = defaultRescue
	}
	if config.Concurrency == 0 {
		config.Concurrency = 1
	}
	// LISTEN holds one pool connection while transactions and jobs still need another.
	if config.BackupOnly && config.ProvidersOnly || pool == nil || pool.Config().MaxConns < 2 || bind == nil || config.JobTimeout <= 0 || config.RescueStuckJobsAfter <= config.JobTimeout ||
		config.PollInterval < 0 || config.Concurrency < 1 {
		return nil, errcode.REQ006
	}
	driver := riverpgxv5.New(pool)
	publisher, err := river.NewClient(driver, &river.Config{
		Schema: schema, SkipUnknownJobCheck: true, Logger: config.Logger,
	})
	if err != nil {
		return nil, err
	}
	r := &River{config: config, driver: driver, publisher: publisher}
	r.binder = bind(r.Enqueue)
	if r.binder == nil {
		return nil, errcode.REQ006
	}
	return r, nil
}

type stepDelivery struct {
	OrgID       ports.ID        `json:"org_id" river:"unique"`
	OutboxID    ports.ID        `json:"outbox_id" river:"unique"`
	OperationID ports.ID        `json:"operation_id"`
	Step        work.StepNumber `json:"step_no"`
	Generation  work.Generation `json:"trust_generation"`
}

func (stepDelivery) Kind() string { return "operation.step" }

func (job stepDelivery) notice() ports.DispatchNotice {
	return ports.DispatchNotice{
		DispatchRef: ports.DispatchRef{OrganizationID: job.OrgID, OutboxID: job.OutboxID},
		OperationID: ports.OperationID(job.OperationID), Step: job.Step, TrustGeneration: job.Generation,
	}
}

const buildQueue = "git-build"
const backupQueue = "backup"
const providerQueue = "edge-provider"

func (r *River) Enqueue(ctx context.Context, tx pgx.Tx, n ports.DispatchNotice) error {
	if n.NotificationJob {
		return r.enqueueNotification(ctx, tx, n.DispatchRef)
	}
	queue := river.QueueDefault
	if n.BackupJob {
		queue = backupQueue
	} else if n.BuildJob {
		queue = buildQueue
	} else if n.ProviderJob {
		queue = providerQueue
	}
	_, err := r.publisher.InsertTx(ctx, tx, stepDelivery{
		OrgID: n.OrganizationID, OutboxID: n.OutboxID, OperationID: ports.ID(n.OperationID),
		Step: n.Step, Generation: n.TrustGeneration,
	}, &river.InsertOpts{Queue: queue, MaxAttempts: maxAttempts, UniqueOpts: river.UniqueOpts{
		ByArgs:  true,
		ByState: append(rivertype.UniqueOptsByStateDefault(), rivertype.JobStateCancelled, rivertype.JobStateDiscarded),
	}})
	return err
}

func (r *River) Dispatch(ctx context.Context, ref ports.DispatchRef) error {
	return Publish(ctx, r.binder, ref)
}

func (r *River) Consume(ctx context.Context, handler ports.DispatchHandler) error {
	if handler == nil {
		return errcode.REQ006
	}
	if ctx.Err() != nil {
		return nil
	}
	client, err := river.NewClient(r.driver, r.consumerConfig(handler))
	if err != nil {
		return err
	}
	if err := client.Start(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	select {
	case <-client.Stopped():
		return nil
	case <-ctx.Done():
	}
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return client.StopAndCancel(stop)
}

func (r *River) consumerConfig(handler ports.DispatchHandler) *river.Config {
	// A dedicated role must never subscribe to maintenance, notifications
	// or another role's queues just because shared dependencies are populated.
	config := r.config
	if config.BackupOnly || config.ProvidersOnly {
		config.RetainWebhooks, config.ProcessWebhooks, config.PollGitHub, config.CollectRegistryImages = nil, nil, nil, nil
		config.NotificationHandler = nil
		config.IncludeProviders = false
		if config.ProvidersOnly {
			config.BackupHandler = nil
		}
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, stepWorker{
		handle: handler, backup: config.BackupHandler, recordExecutorWait: config.RecordExecutorWait,
		logger: config.Logger, classify: config.ClassifyFailure,
	})
	var periodic []*river.PeriodicJob
	if config.RetainWebhooks != nil {
		river.AddWorker(workers, periodicWorker[webhookRetention]{run: config.RetainWebhooks})
		periodic = append(periodic, periodicInterval(time.Hour, webhookRetention{}))
	}
	if config.ProcessWebhooks != nil {
		river.AddWorker(workers, periodicWorker[webhookProcess]{run: config.ProcessWebhooks})
		periodic = append(periodic, periodicInterval(5*time.Second, webhookProcess{}))
	}
	if config.PollGitHub != nil {
		river.AddWorker(workers, periodicWorker[gitHubPoll]{run: config.PollGitHub})
		periodic = append(periodic, periodicInterval(time.Minute, gitHubPoll{}))
	}
	if config.CollectRegistryImages != nil {
		river.AddWorker(workers, periodicWorker[registryCollection]{run: config.CollectRegistryImages})
		periodic = append(periodic, periodicInterval(24*time.Hour, registryCollection{}))
	}
	queue := river.QueueDefault
	if config.BackupOnly {
		queue = backupQueue
	} else if config.ProvidersOnly {
		queue = providerQueue
	}
	queues := map[string]river.QueueConfig{queue: {MaxWorkers: config.Concurrency}}
	if queue == river.QueueDefault {
		// A build waits for the builder while holding a pool slot. Leave the
		// regular worker free for unrelated rollouts and rollback requests.
		queues[buildQueue] = river.QueueConfig{MaxWorkers: config.Concurrency}
	}
	if len(periodic) != 0 {
		// Serialize supply maintenance without occupying the deployment worker.
		queues[periodicQueue] = river.QueueConfig{MaxWorkers: 1}
	}
	if config.NotificationHandler != nil {
		river.AddWorker(workers, notificationWorker{deliver: config.NotificationHandler})
		queues[notificationQueue] = river.QueueConfig{MaxWorkers: config.Concurrency}
	}
	if config.IncludeProviders {
		queues[providerQueue] = river.QueueConfig{MaxWorkers: config.Concurrency}
	}
	if config.BackupHandler != nil {
		queues[backupQueue] = river.QueueConfig{MaxWorkers: config.Concurrency}
	}
	return &river.Config{
		Schema: schema, Logger: config.Logger, Workers: workers, PeriodicJobs: periodic,
		Queues:     queues,
		JobTimeout: config.JobTimeout, RescueStuckJobsAfter: config.RescueStuckJobsAfter,
		FetchPollInterval: config.PollInterval,
	}
}

type stepWorker struct {
	river.WorkerDefaults[stepDelivery]
	handle             ports.DispatchHandler
	backup             ports.DispatchHandler
	recordExecutorWait func(context.Context, ports.DispatchNotice) (time.Duration, error)
	logger             *slog.Logger
	classify           func(error) string
}

func (w stepWorker) Work(ctx context.Context, job *river.Job[stepDelivery]) error {
	if err := ctx.Err(); err != nil {
		return workerError(ctx, err)
	}
	handle := w.handle
	if w.backup != nil && job.Queue == backupQueue {
		handle = w.backup
	}
	err := handle(ctx, job.Args.notice())
	if result, settled := settledDelivery(err); settled {
		return result
	}
	var unavailable interface{ ExecutorUnavailable() bool }
	if errors.As(err, &unavailable) && unavailable.ExecutorUnavailable() {
		return w.deferExecutor(ctx, job)
	}
	return w.failure(ctx, job, err)
}

// The executor wait transaction can encounter the same lease, cancellation
// and trust checks as the initial dispatch.
func settledDelivery(err error) (error, bool) {
	var done interface{ DeliveryComplete() bool }
	switch {
	case err == nil, errors.Is(err, errcode.WORK002), errors.As(err, &done) && done.DeliveryComplete():
		return nil, true
	case errors.Is(err, errcode.WORK003), errors.Is(err, errcode.AGENT003), errors.Is(err, errcode.RES001):
		return river.JobCancel(errcode.Of(err)), true
	default:
		return nil, false
	}
}

// An interrupted job must remain available after a worker shutdown without
// spending an attempt. An independent timeout or a canceled child operation
// still uses normal retries. Never persist the error's private cause.
func workerError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) && errors.Is(err, context.Canceled) {
		return river.JobSnooze(0)
	}
	return errcode.Of(err)
}

// River persists the returned error. Keep private causes out of both the job
// record and the warning, even if a classifier returns an unexpected string.
func (w stepWorker) failure(ctx context.Context, job *river.Job[stepDelivery], err error) error {
	var delay interface{ RetryAfter() time.Duration }
	if errors.As(err, &delay) {
		// A missing or expired provider hint must not trigger an immediate,
		// unlimited retry. Leave those failures to River's bounded backoff.
		if retry := delay.RetryAfter(); retry > 0 {
			return river.JobSnooze(retry)
		}
	}
	code := workerError(ctx, err)
	if errors.Is(code, errcode.PLATFORM001) {
		attempt := 0
		if job.JobRow != nil {
			attempt = job.Attempt
		}
		w.log().WarnContext(ctx, "dispatch step failed without a classification",
			"operation", job.Args.OperationID.String(), "step", job.Args.Step,
			"attempt", attempt, "dispatch_failure", w.failureLabel(err))
	}
	return code
}

func (w stepWorker) failureLabel(err error) string {
	if w.classify != nil {
		switch label := w.classify(err); label {
		case "store", "deadline", "canceled", "signer-unavailable", "signer-denied", "codec", "other":
			return label
		default:
			return "other"
		}
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "other"
	}
}

func (w stepWorker) log() *slog.Logger {
	if w.logger != nil {
		return w.logger
	}
	return slog.Default()
}

func (w stepWorker) deferExecutor(ctx context.Context, job *river.Job[stepDelivery]) error {
	if w.recordExecutorWait == nil {
		return errcode.WORK001
	}
	delay, err := w.recordExecutorWait(ctx, job.Args.notice())
	if err != nil {
		if result, settled := settledDelivery(err); settled {
			return result
		}
		return w.failure(ctx, job, err)
	}
	if delay < 0 {
		return errcode.WORK001
	}
	if delay > 0 {
		return river.JobSnooze(delay)
	}
	w.log().WarnContext(ctx, "edge executor wait completed", "operation", job.Args.OperationID.String())
	return nil
}

type webhookRetention struct{}

func (webhookRetention) Kind() string { return "webhook.retention" }

type webhookProcess struct{}

func (webhookProcess) Kind() string { return "webhook.process" }

type gitHubPoll struct{}

func (gitHubPoll) Kind() string { return "github.poll" }

type registryCollection struct{}

func (registryCollection) Kind() string { return "registry.collect" }

type periodicWorker[T river.JobArgs] struct {
	river.WorkerDefaults[T]
	run func(context.Context) error
}

func (w periodicWorker[T]) Work(ctx context.Context, _ *river.Job[T]) error {
	if err := ctx.Err(); err != nil {
		return workerError(ctx, err)
	}
	if err := w.run(ctx); err != nil {
		return workerError(ctx, err)
	}
	return nil
}

func periodicInterval(period time.Duration, args river.JobArgs) *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(period), func() (river.JobArgs, *river.InsertOpts) {
		return args, &river.InsertOpts{Queue: periodicQueue, UniqueOpts: river.UniqueOpts{ByPeriod: period}}
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// Migrate installs River through the dedicated migrator pool and then ensures
// the state indexes. The installer applies db/river-access.sql with its fixed
// installation ID before workers start. Runs are serialized by an advisory
// lock: River's migrator takes no lock, and an overlapping run would drop the
// index that the first run is still building.
func Migrate(ctx context.Context, migratorPool *pgxpool.Pool) error {
	if migratorPool == nil {
		return errcode.REQ006
	}
	lock, err := lockMigrate(ctx, migratorPool)
	if err != nil {
		return err
	}
	defer endMigrateSession(ctx, lock)
	migrator, err := rivermigrate.New(riverpgxv5.New(migratorPool), &rivermigrate.Config{Schema: schema})
	if err != nil {
		return err
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return err
	}
	return ensureStateIndexes(ctx, migratorPool)
}

// migrateLock names the advisory lock that Migrate holds for a whole run. The
// goose migration river_job_state_indexes refuses to run while it is held.
const migrateLock = "codename/queue/migrate"

// migrateLockPoll is how often a waiting Migrate asks for the lock again.
const migrateLockPoll = 100 * time.Millisecond

// lockMigrate takes the migrate lock on a session of its own, outside the pool
// that runs the DDL, and returns that session. The lock is polled instead of
// awaited: a statement waiting for it would hold a snapshot, and the holder's
// concurrent index build waits for every older snapshot before it marks the
// index valid, so the two runs would wait for each other.
func lockMigrate(ctx context.Context, pool *pgxpool.Pool) (*pgx.Conn, error) {
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		return nil, err
	}
	poll := time.NewTicker(migrateLockPoll)
	defer poll.Stop()
	for {
		var locked bool
		if err := conn.QueryRow(ctx, "SELECT pg_catalog.pg_try_advisory_lock(pg_catalog.hashtextextended($1, 0))",
			migrateLock).Scan(&locked); err != nil {
			endMigrateSession(ctx, conn)
			return nil, err
		}
		if locked {
			return conn, nil
		}
		select {
		case <-ctx.Done():
			endMigrateSession(ctx, conn)
			return nil, ctx.Err()
		case <-poll.C:
		}
	}
}

// endMigrateSession releases the migrate lock and closes its session, even
// after ctx is cancelled, so the next run can take the lock once Migrate
// returns. Closing the session would release it as well, but only after the
// server notices.
func endMigrateSession(ctx context.Context, conn *pgx.Conn) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = conn.Exec(cleanup, "SELECT pg_catalog.pg_advisory_unlock_all()")
	_ = conn.Close(cleanup)
}

// stateIndexes keep River's state predicates indexable under the queue RLS
// policy. queue_delivery is a security barrier and River's enum comparisons
// are not leakproof, so they cannot become conditions of River's own indexes;
// a partial index on a fixed state is chosen by predicate proof instead. The
// goose migration river_job_state_indexes builds the same definitions for
// installations upgraded with goose alone.
var stateIndexes = [...]struct{ name, definition string }{
	{"codename_river_job_available", "(queue, priority, scheduled_at, id) WHERE state = 'available'"},
	{"codename_river_job_scheduled", "(priority, scheduled_at, id) WHERE state IN ('retryable', 'scheduled')"},
	{"codename_river_job_running", "(id) WHERE state = 'running'"},
}

// ensureStateIndexes builds each state index concurrently, outside any
// transaction, so River writers keep running. A failed concurrent build
// leaves an invalid index under the same name: that index is dropped
// concurrently and built again, while a valid index is kept. The caller holds
// the migrate lock, so no other run is still building an invalid index here.
func ensureStateIndexes(ctx context.Context, pool *pgxpool.Pool) error {
	for _, index := range stateIndexes {
		qualified := schema + "." + index.name
		var valid bool
		err := pool.QueryRow(ctx, "SELECT indisvalid FROM pg_catalog.pg_index WHERE indexrelid = pg_catalog.to_regclass($1)",
			qualified).Scan(&valid)
		switch {
		case err == nil && valid:
			continue
		case err == nil:
			if _, err := pool.Exec(ctx, "DROP INDEX CONCURRENTLY IF EXISTS "+qualified); err != nil {
				return err
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if _, err := pool.Exec(ctx, "CREATE INDEX CONCURRENTLY IF NOT EXISTS "+index.name+" ON "+schema+".river_job "+
			index.definition); err != nil {
			return err
		}
	}
	return nil
}
