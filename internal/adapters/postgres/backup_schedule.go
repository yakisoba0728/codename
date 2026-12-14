package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/codename-dev/codename/internal/domain/policy"
	"github.com/codename-dev/codename/internal/domain/recovery"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// ScheduledBackup reports what one scheduler pass did for a policy whose daily backup was due.
type ScheduledBackup struct {
	Policy work.ID
	// Operation is the create admitted for Slot. It is zero when another scheduler
	// admitted the slot first or when Blocked names why nothing was admitted.
	Operation work.ID
	Slot      time.Time
	Blocked   errcode.Code
}

var errBackupSlotTaken = errors.New("scheduled backup slot was admitted by another scheduler")

// ScheduleDailyBackups admits the due daily backup of each policy of the installation
// owner. It runs in the API role as the installation's system subject. The tenant write
// lock serializes concurrent schedulers, and the unique (policy, slot) record keeps a
// slot to one operation across restarts.
func (s *Store) ScheduleDailyBackups(ctx context.Context, installation ports.ID, actor ports.Principal, ids ports.IDSource) ([]ScheduledBackup, error) {
	if s.role != API || !actor.Valid() || actor.Kind() != model.SubjectSystem || ids == nil || installation == (ports.ID{}) {
		return nil, errcode.REQ006
	}
	org, err := s.backupScheduleOwner(ctx, installation)
	if err != nil || org == (work.ID{}) {
		return nil, err
	}
	scope, err := model.NewTenantScope(actor, work.ScopeOrganization, model.ScopeRef{InstallationID: installation, OrganizationID: org})
	if err != nil {
		return nil, errcode.RES001
	}
	var due []work.ID
	err = s.InTenantTx(ctx, scope, ports.ReadOnly, func(ctx context.Context, txn ports.TenantTx) error {
		rows, err := readBackupScheduleHistory(ctx, txn.(*tenantTx).queries, scope.Ref(), work.ID{})
		for _, row := range rows {
			if backupHistory(row).Pending(row.CheckedAt.Time) {
				due = append(due, row.ID.Bytes)
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	results := make([]ScheduledBackup, 0, len(due))
	for _, id := range due {
		result, err := s.admitScheduledBackup(ctx, scope, id, ids)
		if err != nil {
			return results, err
		}
		if result != (ScheduledBackup{}) {
			results = append(results, result)
		}
	}
	return results, nil
}

func (s *Store) backupScheduleOwner(ctx context.Context, installation ports.ID) (work.ID, error) {
	var org work.ID
	err := s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := sqlgen.New(tx.Conn()).WithTx(tx)
		if err := q.BindInstallation(ctx, postgresID(installation)); err != nil {
			return databaseError("could not bind backup schedule installation", err)
		}
		id, err := q.OwnerOrganization(ctx, postgresID(installation))
		// An installation without an owner has not been bootstrapped and has no policy.
		org = id.Bytes
		return lookupError(err)
	})
	return org, err
}

func readBackupScheduleHistory(ctx context.Context, q *sqlgen.Queries, ref model.ScopeRef, policy work.ID) ([]sqlgen.ReadBackupScheduleHistoryRow, error) {
	rows, err := q.ReadBackupScheduleHistory(ctx, sqlgen.ReadBackupScheduleHistoryParams{
		StallSeconds: recovery.BackupInterval.Seconds(), OrgID: postgresID(ref.OrganizationID),
		InstallationID: postgresID(ref.InstallationID), PolicyID: postgresID(policy),
	})
	return rows, databaseError("could not read backup schedule", err)
}

func backupHistory(row sqlgen.ReadBackupScheduleHistoryRow) recovery.BackupHistory {
	history := recovery.BackupHistory{Anchor: row.CreatedAt.Time, InFlight: row.InFlight}
	if row.LastSuccess.Valid {
		history.LastSuccess = row.LastSuccess.Time
	}
	return history
}

func (s *Store) admitScheduledBackup(ctx context.Context, scope ports.TenantScope, policyID work.ID, ids ports.IDSource) (ScheduledBackup, error) {
	result := ScheduledBackup{Policy: policyID}
	err := s.InTenantTx(ctx, scope, ports.ReadWrite, func(ctx context.Context, txn ports.TenantTx) error {
		tx := txn.(*tenantTx)
		slot, checkedAt, blocked, err := tx.dueBackupSlot(ctx, policyID)
		if err != nil || slot.IsZero() {
			result.Blocked = blocked
			return err
		}
		result.Slot = slot
		review, blocked, err := tx.scheduledBackupReview(ctx, policyID, checkedAt)
		if err != nil || blocked != "" {
			result.Blocked = blocked
			return err
		}
		result.Operation, err = tx.insertScheduledBackup(ctx, ids, review, slot)
		return err
	})
	switch {
	case errors.Is(err, errBackupSlotTaken):
		return ScheduledBackup{Policy: policyID, Slot: result.Slot}, nil
	case errcode.Of(err) == errcode.PLATFORM002:
		// The upgrade write hold refuses the tenant transaction itself.
		return ScheduledBackup{Policy: policyID, Blocked: errcode.PLATFORM002}, nil
	case err != nil:
		return ScheduledBackup{}, err
	}
	if result.Operation == (work.ID{}) && result.Blocked == "" {
		return ScheduledBackup{}, nil
	}
	return result, nil
}

// dueBackupSlot rereads the policy under the tenant write lock and returns the slot
// that is due now, or the code of the condition that keeps a due backup from running.
func (tx *tenantTx) dueBackupSlot(ctx context.Context, policyID work.ID) (slot, checkedAt time.Time, blocked errcode.Code, err error) {
	ref := tx.session.scope.Ref()
	if err := checkBackupWritable(ctx, tx.queries, ref.InstallationID); err != nil {
		return time.Time{}, time.Time{}, errcode.Of(err), errorUnlessCode(err, errcode.PLATFORM002)
	}
	rows, err := readBackupScheduleHistory(ctx, tx.queries, ref, policyID)
	if err != nil || len(rows) != 1 {
		return time.Time{}, time.Time{}, "", err
	}
	rule, err := backupScheduleRule(ctx, tx.queries, ref.InstallationID)
	if err != nil {
		return time.Time{}, time.Time{}, "", err
	}
	history, checkedAt := backupHistory(rows[0]), rows[0].CheckedAt.Time
	slot, due, _, err := rule.Slot(checkedAt, history)
	switch {
	case err != nil && history.Pending(checkedAt):
		return time.Time{}, time.Time{}, errcode.BACKUP002, nil
	case err != nil || !due:
		return time.Time{}, time.Time{}, "", nil
	}
	return slot.UTC(), checkedAt, "", nil
}

// backupScheduleRule reads the recovery evidence that a standard installation needs before
// a backup runs. The worker checks storage separation against the live credentials.
func backupScheduleRule(ctx context.Context, q *sqlgen.Queries, install work.ID) (recovery.BackupPolicy, error) {
	installation := postgresID(install)
	profile, err := q.BackupIsolationProfile(ctx, installation)
	if err != nil {
		return recovery.BackupPolicy{}, databaseError("could not read backup isolation profile", err)
	}
	at, err := q.BackupCheckpointVerifiedAt(ctx, installation)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return recovery.BackupPolicy{}, databaseError("could not check recovery evidence", err)
	}
	return recovery.BackupPolicy{Evaluation: profile == "evaluation", CheckpointConfigured: err == nil,
		CheckpointVerified: at.Valid, CheckpointSeparate: true}, nil
}

func errorUnlessCode(err error, code errcode.Code) error {
	if errcode.Of(err) == code {
		return nil
	}
	return err
}

type scheduledBackupReview struct {
	review           backupJobReview
	policyGeneration int64
	trustGeneration  int64
	checkedAt        time.Time
	org              pgtype.UUID
}

// scheduledBackupReview resolves the approved policy exactly as a manual create plan does.
func (tx *tenantTx) scheduledBackupReview(ctx context.Context, policyID work.ID, checkedAt time.Time) (scheduledBackupReview, errcode.Code, error) {
	ref := tx.session.scope.Ref()
	review, err := resolveBackupJob(ctx, tx.queries, ref, BackupCreateAction, policyID)
	if code := errcode.Of(err); code == errcode.RES001 || code == errcode.BACKUP001 {
		return scheduledBackupReview{}, code, nil
	}
	if err != nil {
		return scheduledBackupReview{}, "", err
	}
	credential, err := tx.SecretVersion(ctx, review.Credential)
	if errors.Is(err, ErrNotFound) || err == nil && credential.Purpose != "backup" {
		return scheduledBackupReview{}, errcode.BACKUP001, nil
	}
	if err != nil {
		return scheduledBackupReview{}, "", err
	}
	org := tx.org()
	generations, err := tx.queries.ReadBackupScheduleGenerations(ctx, sqlgen.ReadBackupScheduleGenerationsParams{
		OrgID: org, InstallationID: postgresID(ref.InstallationID),
	})
	if err != nil {
		return scheduledBackupReview{}, "", databaseError("could not read backup schedule generations", err)
	}
	if generations.TrustGeneration <= 0 || generations.PolicyGeneration <= 0 || review.PolicyGeneration <= 0 {
		return scheduledBackupReview{}, "", errcode.PLATFORM001
	}
	return scheduledBackupReview{review: review, policyGeneration: generations.PolicyGeneration,
		trustGeneration: generations.TrustGeneration, checkedAt: checkedAt, org: org}, "", nil
}

// insertScheduledBackup writes an applied system plan, the slot, its operation and the
// outbox notice in the caller's transaction, as an approved manual create would leave them.
func (tx *tenantTx) insertScheduledBackup(ctx context.Context, ids ports.IDSource, scheduled scheduledBackupReview, slot time.Time) (work.ID, error) {
	var generated [4]ports.ID
	for i := range generated {
		id, err := ids.New()
		if err != nil {
			return work.ID{}, err
		}
		generated[i] = id
	}
	planID, operation, schedule, outbox := generated[0], generated[1], generated[2], generated[3]
	review := scheduled.review
	input, err := json.Marshal(struct {
		BaseGeneration int64     `json:"baseGeneration"`
		Policy         work.ID   `json:"policyRef"`
		Due            time.Time `json:"dueAt"`
	}{review.PolicyGeneration, review.Policy, slot})
	if err != nil {
		return work.ID{}, err
	}
	diff, err := json.Marshal([]backupJobReview{review})
	if err != nil {
		return work.ID{}, err
	}
	inputDigest, diffDigest := sha256.Sum256(input), sha256.Sum256(diff)
	planDigest := sha256.Sum256(append(append([]byte("codename/backup-schedule/v1\x00"), inputDigest[:]...), diffDigest[:]...))
	rule, _ := policy.Lookup(BackupCreateAction)
	actor := postgresID(work.ID(tx.session.PrincipalID()))
	if err := tx.queries.BindObjectIndex(ctx, postgresID(planID)); err != nil {
		return work.ID{}, lookupError(err)
	}
	err = tx.queries.InsertChangePlan(ctx, sqlgen.InsertChangePlanParams{
		OrgID: scheduled.org, ID: postgresID(planID), ActorID: actor, ActorKind: "system", Action: string(BackupCreateAction),
		SubjectKind: "BackupPolicy", SubjectID: postgresID(review.Policy), TypedInput: input, SanitizedDiff: diff,
		InputDigest: inputDigest[:], DiffDigest: diffDigest[:], PlanDigest: planDigest[:],
		BaseGeneration: review.PolicyGeneration, BasePolicyGeneration: scheduled.policyGeneration,
		TrustGeneration: scheduled.trustGeneration, RiskLevel: sqlgen.Risk(rule.Risk), Impact: "data",
		Phase: sqlgen.PlanPhaseApplied, ChangeCount: 1, ResourceFence: int64(0),
		ExpiresAt: timestamp(scheduled.checkedAt.Add(15 * time.Minute)),
	})
	if err != nil {
		return work.ID{}, databaseError("could not write scheduled backup plan", err)
	}
	if err := tx.queries.IndexPlan(ctx, sqlgen.IndexPlanParams{ID: postgresID(planID), OrgID: scheduled.org}); err != nil {
		return work.ID{}, databaseError("could not index scheduled backup plan", err)
	}
	if err := tx.queries.BindObjectIndex(ctx, postgresID(operation)); err != nil {
		return work.ID{}, lookupError(err)
	}
	count, err := tx.queries.InsertScheduledBackupOperation(ctx, sqlgen.InsertScheduledBackupOperationParams{
		ScheduleID: postgresID(schedule), DueAt: timestamp(slot), OperationID: postgresID(operation),
		OrgID: scheduled.org, PlanID: postgresID(planID),
	})
	if err != nil {
		return work.ID{}, databaseError("could not admit scheduled backup", err)
	}
	if count == 0 {
		return work.ID{}, errBackupSlotTaken
	}
	ref := tx.session.scope.Ref()
	if err := tx.InsertNotice(ctx, ports.DispatchNotice{
		DispatchRef: ports.DispatchRef{OrganizationID: ref.OrganizationID, OutboxID: outbox},
		OperationID: ports.OperationID(operation), Step: 1, TrustGeneration: work.Generation(scheduled.trustGeneration),
	}); err != nil {
		return work.ID{}, err
	}
	count, err = tx.queries.RecordOperationAcceptance(ctx, sqlgen.RecordOperationAcceptanceParams{ID: scheduled.org, ID_2: postgresID(operation)})
	if err := affected("could not record scheduled backup acceptance", count, err); err != nil {
		return work.ID{}, err
	}
	fields, err := json.Marshal(map[string]string{"policy": review.Policy.String(), "dueAt": slot.Format(time.RFC3339)})
	if err != nil {
		return work.ID{}, err
	}
	return operation, databaseError("could not audit scheduled backup", tx.queries.WriteTenantAudit(ctx, sqlgen.WriteTenantAuditParams{
		OrgID: scheduled.org, SubjectActor: actor, OperationID: postgresID(operation), RequestID: postgresID(operation),
		Action: "operation.schedule-backup", Result: "completed", SafeFields: fields,
	}))
}
