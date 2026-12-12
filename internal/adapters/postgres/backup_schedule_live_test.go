package postgres

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type backupScheduleFixture struct {
	t            *testing.T
	ctx          context.Context
	admin        *pgx.Conn
	api, restart *Store
	worker       *Store
	actor        ports.Principal
	ref          model.ScopeRef
	policies     []work.ID
}

func openBackupScheduleFixture(t *testing.T) *backupScheduleFixture {
	t.Helper()
	ctx, api := openFixture(t, API)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	t.Cleanup(cancel)
	ref := scopeA.Ref()
	restart, err := Open(ctx, fixtureDSN(t, API), API, 2)
	requireOK(t, err)
	t.Cleanup(restart.Close)
	worker, err := OpenWorker(ctx, fixtureDSN(t, Worker), ref.InstallationID, 2, time.Minute)
	requireOK(t, err)
	t.Cleanup(worker.Close)
	actor, err := model.NewSubject(model.SubjectID(ref.InstallationID), model.SubjectSystem)
	requireOK(t, err)
	f := &backupScheduleFixture{t: t, ctx: ctx, admin: fixtureAdmin(t, ctx), api: api, restart: restart,
		worker: worker, actor: actor, ref: ref}
	f.isolate()
	return f
}

// isolate starts from a writable installation and puts the shared fixture back afterwards:
// earlier tests may leave it locked, and later tests expect no due dispatch of their organization.
func (f *backupScheduleFixture) isolate() {
	f.t.Helper()
	ref := f.ref
	var profile string
	var restoreLocked, upgradeLocked bool
	var issuance *string
	requireOK(f.t, f.admin.QueryRow(f.ctx, `SELECT isolation_profile, restore_locked, upgrade_failed_locked, issuance_lock_reason
		FROM codename.installations WHERE id=$1`, ref.InstallationID).Scan(&profile, &restoreLocked, &upgradeLocked, &issuance))
	var dispatchAt *time.Time
	err := f.admin.QueryRow(f.ctx, "SELECT next_check_at FROM codename.dispatch_organizations WHERE org_id=$1", ref.OrganizationID).Scan(&dispatchAt)
	if !errors.Is(err, pgx.ErrNoRows) {
		requireOK(f.t, err)
	}
	f.exec(`UPDATE codename.installations SET isolation_profile='evaluation', restore_locked=false, upgrade_failed_locked=false,
		issuance_lock_reason=NULL WHERE id=$1`, ref.InstallationID)
	f.t.Cleanup(func() {
		f.restore(`UPDATE codename.installations SET isolation_profile=$2, restore_locked=$3, upgrade_failed_locked=$4,
			issuance_lock_reason=$5 WHERE id=$1`, ref.InstallationID, profile, restoreLocked, upgradeLocked, issuance)
		// No dispatcher runs here: publish the notices the scheduler wrote and restore the dispatch time.
		f.restore(`UPDATE codename.outbox x SET published_at=statement_timestamp() FROM codename.operations o
			WHERE (x.org_id, x.operation_id) = (o.org_id, o.id) AND o.org_id=$1 AND o.subject_id=ANY($2) AND x.published_at IS NULL`,
			ref.OrganizationID, f.policies)
		if dispatchAt == nil {
			f.restore("DELETE FROM codename.dispatch_organizations WHERE org_id=$1", ref.OrganizationID)
		} else {
			f.restore("UPDATE codename.dispatch_organizations SET next_check_at=$2 WHERE org_id=$1", ref.OrganizationID, *dispatchAt)
		}
	})
}

func (f *backupScheduleFixture) exec(sql string, args ...any) {
	f.t.Helper()
	adminExec(f.t, f.ctx, f.admin, sql, args...)
}

// restore runs in cleanup, after the test context is canceled.
func (f *backupScheduleFixture) restore(sql string, args ...any) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(f.ctx), 5*time.Second)
	defer cancel()
	adminExec(f.t, ctx, f.admin, sql, args...)
}

// policy approves a daily policy with its own destination and backup credential. The
// policy was approved age ago by the database clock.
func (f *backupScheduleFixture) policy(age time.Duration) (policy, credential work.ID) {
	f.t.Helper()
	secret, version, destination, policy := newScheduleID(f.t), newScheduleID(f.t), newScheduleID(f.t), newScheduleID(f.t)
	name := "schedule-" + policy.String()[:8]
	org, install := f.ref.OrganizationID, f.ref.InstallationID
	f.exec("INSERT INTO codename.secret_refs (org_id,id,secret_key,delivery_mode) VALUES ($1,$2,'SCHEDULE_'||upper(substr($3,1,8)),'file')",
		org, secret, policy.String())
	f.exec("INSERT INTO codename.secret_versions (org_id,id,secret_id,version_no,purpose) VALUES ($1,$2,$3,1,'backup')", org, version, secret)
	f.exec("INSERT INTO codename.secret_payloads (org_id,version_id,key_id,ciphertext,purpose) VALUES ($1,$2,'fixture',$3,'backup')",
		org, version, bytes.Repeat([]byte{1}, 32))
	f.exec(`INSERT INTO codename.backup_destinations (org_id,id,installation_id,name,endpoint,bucket,prefix,credential_version_id)
		VALUES ($1,$2,$3,$4,'https://s3.example.test','archive-bucket',$5,$6)`, org, destination, install, name, name, version)
	f.exec(`INSERT INTO codename.backup_policies (org_id,id,installation_id,name,destination_id,retention_days,created_at,updated_at)
		VALUES ($1,$2,$3,$4,$5,14,statement_timestamp()-$6::interval,statement_timestamp()-$6::interval)`,
		org, policy, install, name, destination, age)
	f.policies = append(f.policies, policy)
	return policy, version
}

func newScheduleID(t *testing.T) work.ID {
	t.Helper()
	value, err := (id.Random{}).New()
	requireOK(t, err)
	return value
}

// advance moves every stored time of the policy back, as if the clock had moved forward.
func (f *backupScheduleFixture) advance(policy work.ID, elapsed time.Duration) {
	f.t.Helper()
	org := f.ref.OrganizationID
	f.exec("UPDATE codename.backup_policies SET created_at=created_at-$3::interval WHERE org_id=$1 AND id=$2", org, policy, elapsed)
	f.exec("UPDATE codename.backups SET completed_at=completed_at-$3::interval WHERE org_id=$1 AND policy_id=$2 AND completed_at IS NOT NULL",
		org, policy, elapsed)
	f.exec("UPDATE codename.scheduled_actions SET due_at=due_at-$3::interval WHERE org_id=$1 AND policy_id=$2", org, policy, elapsed)
	f.exec("UPDATE codename.operations SET created_at=created_at-$3::interval WHERE org_id=$1 AND subject_id=$2", org, policy, elapsed)
}

func (f *backupScheduleFixture) schedule(store *Store, policy work.ID) ScheduledBackup {
	f.t.Helper()
	results, err := store.ScheduleDailyBackups(f.ctx, f.ref.InstallationID, f.actor, id.Random{})
	requireOK(f.t, err)
	var found ScheduledBackup
	for _, result := range results {
		if result.Policy == policy {
			if found != (ScheduledBackup{}) {
				f.t.Fatalf("policy reported twice in one pass: %+v", results)
			}
			found = result
		}
	}
	return found
}

func (f *backupScheduleFixture) admitted(store *Store, policy work.ID) (work.ID, time.Time) {
	f.t.Helper()
	result := f.schedule(store, policy)
	if result.Operation == (work.ID{}) || result.Blocked != "" || result.Slot.IsZero() {
		f.t.Fatalf("due backup was not admitted: %+v", result)
	}
	return result.Operation, result.Slot
}

func (f *backupScheduleFixture) operations(policy work.ID) int {
	f.t.Helper()
	var count int
	requireOK(f.t, f.admin.QueryRow(f.ctx, `SELECT count(*) FROM codename.operations
		WHERE org_id=$1 AND subject_id=$2 AND action='planBackupCreate'`, f.ref.OrganizationID, policy).Scan(&count))
	return count
}

func (f *backupScheduleFixture) requireOperations(policy work.ID, want int) {
	f.t.Helper()
	if got := f.operations(policy); got != want {
		f.t.Fatalf("policy has %d backup operations, want %d", got, want)
	}
}

func (f *backupScheduleFixture) requireBlocked(policy work.ID, want errcode.Code) {
	f.t.Helper()
	before := f.operations(policy)
	if result := f.schedule(f.api, policy); result.Blocked != want || result.Operation != (work.ID{}) {
		f.t.Fatalf("blocked schedule = %+v, want %s", result, want)
	}
	f.requireOperations(policy, before)
}

func (f *backupScheduleFixture) job(operation work.ID) BackupJob {
	f.t.Helper()
	var trust int64
	requireOK(f.t, f.admin.QueryRow(f.ctx, "SELECT trust_generation FROM codename.installations WHERE id=$1", f.ref.InstallationID).Scan(&trust))
	job, found, err := f.worker.FindBackupJob(f.ctx, ports.DispatchNotice{DispatchRef: ports.DispatchRef{OrganizationID: f.ref.OrganizationID},
		OperationID: ports.OperationID(operation), Step: 1, TrustGeneration: work.Generation(trust)}, f.ref.InstallationID)
	requireOK(f.t, err)
	if !found || !job.scheduled {
		f.t.Fatalf("worker did not resolve the scheduled backup: found=%t scheduled=%t", found, job.scheduled)
	}
	return job
}

// run executes the scheduled backup through the worker and returns its settled phase.
func (f *backupScheduleFixture) run(operation work.ID, failure error) string {
	f.t.Helper()
	job := f.job(operation)
	fence, _, err := f.worker.StartBackupJob(f.ctx, job)
	requireOK(f.t, err)
	requireOK(f.t, f.worker.FinishBackupJob(f.ctx, job, fence, ports.BackupArchiveResult{Artifact: work.Digest{2}, Manifest: work.Digest{3}}, failure))
	return f.phase(operation)
}

func (f *backupScheduleFixture) phase(operation work.ID) string {
	f.t.Helper()
	var phase string
	requireOK(f.t, f.admin.QueryRow(f.ctx, "SELECT phase::text FROM codename.operations WHERE org_id=$1 AND id=$2",
		f.ref.OrganizationID, operation).Scan(&phase))
	return phase
}

// record reads the policy as the policy API does.
func (f *backupScheduleFixture) record(policy work.ID) sqlgen.ReadBackupPoliciesRow {
	f.t.Helper()
	var rows []sqlgen.ReadBackupPoliciesRow
	requireOK(f.t, f.api.InTenantTx(f.ctx, scopeA, ports.ReadOnly, func(ctx context.Context, tx ports.TenantTx) error {
		var err error
		rows, err = tx.(*tenantTx).queries.ReadBackupPolicies(ctx, sqlgen.ReadBackupPoliciesParams{
			OrgID: postgresID(f.ref.OrganizationID), InstallationID: postgresID(f.ref.InstallationID), ID: postgresID(policy),
			AsOf: timestamp(time.Now().Add(time.Minute)), PageLimit: 1,
		})
		return err
	}))
	if len(rows) != 1 {
		f.t.Fatalf("policy read returned %d records", len(rows))
	}
	return rows[0]
}

func TestBackupScheduleAdmitsDuePolicyOnce(t *testing.T) {
	f := openBackupScheduleFixture(t)
	policy, _ := f.policy(23 * time.Hour)
	if result := f.schedule(f.api, policy); result != (ScheduledBackup{}) {
		t.Fatalf("policy approved 23 hours ago was scheduled: %+v", result)
	}
	f.requireOperations(policy, 0)
	f.advance(policy, time.Hour+time.Minute)
	operation, slot := f.admitted(f.api, policy)

	var created time.Time
	var dueAt time.Time
	var authority, scheduleRef, actorKind, planPhase, audit string
	var outbox, accepted bool
	requireOK(t, f.admin.QueryRow(f.ctx, `SELECT p.created_at, s.due_at, o.authority, o.schedule_ref::text, cp.actor_kind, cp.phase::text,
			EXISTS (SELECT FROM codename.outbox x WHERE x.org_id=o.org_id AND x.operation_id=o.id),
			o.phase = 'Queued',
			coalesce((SELECT a.action FROM codename.audit_events a WHERE a.org_id=o.org_id AND a.operation_id=o.id), '')
		FROM codename.operations o
		JOIN codename.change_plans cp ON (cp.org_id, cp.id) = (o.org_id, o.plan_id)
		JOIN codename.scheduled_actions s ON (s.org_id, s.id) = (o.org_id, o.schedule_ref) AND s.operation_id = o.id
		JOIN codename.backup_policies p ON (p.org_id, p.id) = (o.org_id, o.subject_id)
		WHERE o.org_id=$1 AND o.id=$2`, f.ref.OrganizationID, operation).
		Scan(&created, &dueAt, &authority, &scheduleRef, &actorKind, &planPhase, &outbox, &accepted, &audit))
	if !dueAt.Equal(created.Add(24*time.Hour)) || !slot.Equal(dueAt) || authority != "backup-scheduler" ||
		actorKind != "system" || planPhase != "Applied" || !outbox || !accepted || audit != "operation.schedule-backup" {
		t.Fatalf("scheduled admission: due=%s created=%s slot=%s authority=%s actor=%s plan=%s outbox=%t queued=%t audit=%q",
			dueAt, created, slot, authority, actorKind, planPhase, outbox, accepted, audit)
	}
	// A restarted or second API process sees the queued backup and admits nothing.
	if result := f.schedule(f.restart, policy); result != (ScheduledBackup{}) {
		t.Fatalf("restarted scheduler admitted a second backup: %+v", result)
	}
	f.requireOperations(policy, 1)

	if phase := f.run(operation, nil); phase != "Succeeded" {
		t.Fatalf("scheduled backup settled as %s", phase)
	}
	record := f.record(policy)
	if !record.LastSuccess.Valid || record.AttemptPhase != "Succeeded" || !record.AttemptAt.Valid {
		t.Fatalf("policy read omitted the scheduled success: %+v", record)
	}
	// The next backup is due 24 hours after the last success, not after the slot.
	f.advance(policy, 23*time.Hour)
	if result := f.schedule(f.api, policy); result != (ScheduledBackup{}) {
		t.Fatalf("backup 23 hours after success was scheduled: %+v", result)
	}
	f.advance(policy, time.Hour)
	_, next := f.admitted(f.restart, policy)
	var completed time.Time
	requireOK(t, f.admin.QueryRow(f.ctx, `SELECT completed_at FROM codename.backups WHERE org_id=$1 AND id=$2`,
		f.ref.OrganizationID, operation).Scan(&completed))
	if !next.Equal(completed.Add(24 * time.Hour)) {
		t.Fatalf("next slot %s is not 24 hours after success at %s", next, completed)
	}
	f.requireOperations(policy, 2)
}

func TestBackupScheduleConcurrentSchedulersAdmitOneSlot(t *testing.T) {
	f := openBackupScheduleFixture(t)
	policy, _ := f.policy(25 * time.Hour)
	admitted := 0
	for _, result := range f.scheduleConcurrently(policy, 8) {
		if result.Blocked != "" {
			t.Fatalf("concurrent scheduler was blocked: %+v", result)
		}
		if result.Operation != (work.ID{}) {
			admitted++
		}
	}
	var slots int
	requireOK(t, f.admin.QueryRow(f.ctx, "SELECT count(*) FROM codename.scheduled_actions WHERE org_id=$1 AND policy_id=$2",
		f.ref.OrganizationID, policy).Scan(&slots))
	if admitted != 1 || slots != 1 {
		t.Fatalf("concurrent schedulers admitted %d operations and %d slots", admitted, slots)
	}
	f.requireOperations(policy, 1)
}

// scheduleConcurrently runs passes at once on two API stores, as two API processes would.
func (f *backupScheduleFixture) scheduleConcurrently(policy work.ID, passes int) []ScheduledBackup {
	f.t.Helper()
	var wait sync.WaitGroup
	var mu sync.Mutex
	var results []ScheduledBackup
	var failures []error
	for i := range passes {
		store := f.api
		if i%2 == 1 {
			store = f.restart
		}
		wait.Go(func() {
			pass, err := store.ScheduleDailyBackups(f.ctx, f.ref.InstallationID, f.actor, id.Random{})
			mu.Lock()
			defer mu.Unlock()
			failures = append(failures, err)
			for _, result := range pass {
				if result.Policy == policy {
					results = append(results, result)
				}
			}
		})
	}
	wait.Wait()
	requireOK(f.t, errors.Join(failures...))
	return results
}

func TestBackupScheduleRetriesFailedAndHeldBackups(t *testing.T) {
	f := openBackupScheduleFixture(t)
	failed, _ := f.policy(25 * time.Hour)
	operation, slot := f.admitted(f.api, failed)
	if phase := f.run(operation, errors.New("archive upload failed")); phase != "Failed" {
		t.Fatalf("failed scheduled backup settled as %s", phase)
	}
	record := f.record(failed)
	if record.LastSuccess.Valid || record.AttemptPhase != "Failed" || record.AttemptCode != string(errcode.WORK002) || !record.AttemptAt.Valid {
		t.Fatalf("policy read omitted the scheduled failure: %+v", record)
	}
	// The failed slot is not admitted again; the next retry slot is.
	if result := f.schedule(f.restart, failed); result.Operation != (work.ID{}) || !result.Slot.Equal(slot) {
		t.Fatalf("failed slot was admitted again: %+v", result)
	}
	f.requireOperations(failed, 1)
	f.advance(failed, time.Hour)
	_, retry := f.admitted(f.api, failed)
	if !retry.Equal(slot) {
		t.Fatalf("retry slot %s, want %s one interval after the failed slot", retry, slot)
	}
	f.requireOperations(failed, 2)

	held, _ := f.policy(25 * time.Hour)
	operation, _ = f.admitted(f.api, held)
	// A worker restart after start leaves the result unknown.
	job := f.job(operation)
	fence, _, err := f.worker.StartBackupJob(f.ctx, job)
	requireOK(t, err)
	requireOK(t, f.worker.HoldUnknownBackupJob(f.ctx, job, fence))
	if record := f.record(held); record.AttemptPhase != "Held" || record.AttemptReason != "result-unknown" {
		t.Fatalf("policy read omitted the held backup: %+v", record)
	}
	f.advance(held, time.Hour)
	f.admitted(f.restart, held)
	f.requireOperations(held, 2)

	// A backup that never settles stops blocking the schedule after one interval.
	stuck, _ := f.policy(25 * time.Hour)
	f.admitted(f.api, stuck)
	f.advance(stuck, 23*time.Hour)
	if result := f.schedule(f.api, stuck); result != (ScheduledBackup{}) {
		t.Fatalf("schedule admitted a backup beside a queued one: %+v", result)
	}
	f.advance(stuck, time.Hour+time.Minute)
	f.admitted(f.api, stuck)
	f.requireOperations(stuck, 2)
}

func TestBackupScheduleRefusesBlockedPolicies(t *testing.T) {
	f := openBackupScheduleFixture(t)
	policy, credential := f.policy(25 * time.Hour)
	install := f.ref.InstallationID

	f.exec("UPDATE codename.installations SET restore_locked=true WHERE id=$1", install)
	f.requireBlocked(policy, errcode.PLATFORM002)
	f.exec("UPDATE codename.installations SET restore_locked=false, upgrade_failed_locked=true WHERE id=$1", install)
	f.requireBlocked(policy, errcode.PLATFORM002)
	f.exec("UPDATE codename.installations SET upgrade_failed_locked=false WHERE id=$1", install)

	var verified *time.Time
	err := f.admin.QueryRow(f.ctx, "SELECT verified_at FROM codename.recovery_checkpoint_destinations WHERE installation_id=$1", install).Scan(&verified)
	if !errors.Is(err, pgx.ErrNoRows) {
		requireOK(t, err)
		f.exec("UPDATE codename.recovery_checkpoint_destinations SET verified_at=NULL WHERE installation_id=$1", install)
		t.Cleanup(func() {
			f.restore("UPDATE codename.recovery_checkpoint_destinations SET verified_at=$2 WHERE installation_id=$1", install, verified)
		})
	}
	f.exec("UPDATE codename.installations SET isolation_profile='standard' WHERE id=$1", install)
	f.requireBlocked(policy, errcode.BACKUP002)
	f.exec("UPDATE codename.installations SET isolation_profile='evaluation' WHERE id=$1", install)

	f.exec("UPDATE codename.secret_versions SET revoked_at=statement_timestamp() WHERE org_id=$1 AND id=$2", f.ref.OrganizationID, credential)
	f.requireBlocked(policy, errcode.BACKUP001)
	f.exec("UPDATE codename.secret_versions SET revoked_at=NULL WHERE org_id=$1 AND id=$2", f.ref.OrganizationID, credential)

	operation, _ := f.admitted(f.api, policy)
	// The approved policy is the authority: a changed policy holds the scheduled backup.
	job := f.job(operation)
	f.exec("UPDATE codename.backup_policies SET retention_days=retention_days+1 WHERE org_id=$1 AND id=$2", f.ref.OrganizationID, policy)
	if _, _, err := f.worker.StartBackupJob(f.ctx, job); !errors.Is(err, errcode.WORK002) {
		t.Fatalf("worker started a scheduled backup against a changed policy: %v", err)
	}
	var reason string
	requireOK(t, f.admin.QueryRow(f.ctx, "SELECT coalesce(reason,'') FROM codename.operations WHERE org_id=$1 AND id=$2",
		f.ref.OrganizationID, operation).Scan(&reason))
	if phase := f.phase(operation); phase != "Held" || reason != "policy-changed" {
		t.Fatalf("changed policy left the scheduled backup %s %s", phase, reason)
	}
}

func TestBackupScheduleRequiresSystemSubject(t *testing.T) {
	f := openBackupScheduleFixture(t)
	if _, err := f.api.ScheduleDailyBackups(f.ctx, f.ref.InstallationID, scopeA.Subject(), id.Random{}); !errors.Is(err, errcode.REQ006) {
		t.Fatalf("a human subject ran the scheduler: %v", err)
	}
	if _, err := f.worker.ScheduleDailyBackups(f.ctx, f.ref.InstallationID, f.actor, id.Random{}); !errors.Is(err, errcode.REQ006) {
		t.Fatalf("the worker role ran the scheduler: %v", err)
	}
}
