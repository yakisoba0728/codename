package postgres

import (
	"context"

	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// SlotWork reads the revision and restart ordinal a signed start or retirement
// names. It reports false for input it cannot read.
type SlotWork func(input []byte, retire bool) (revision work.ID, ordinal uint64, ok bool)

// BackfillRetained fills the restart ordinal and creating operation of the
// retained elements an earlier release wrote without them, from the slot's
// completed starts and retirements (failed-candidate follow-up ruling R-3). The
// worker stores a node receipt only after verifying it, so a stored completion
// is a verified one. Only targets that keep such an element are read.
func (store *Store) BackfillRetained(ctx context.Context, scope model.TenantScope, app work.ID, decode SlotWork) error {
	if decode == nil {
		return ErrTenantScope
	}
	return store.updateRollout(ctx, scope, app, func(db *tenantTx, state *releases.State) error {
		for placementID, placement := range state.Placements {
			for targetID, target := range placement.Targets {
				if !target.LegacyRetained() {
					continue
				}
				events, err := db.slotEvents(ctx, target.Target, decode)
				if err != nil {
					return err
				}
				if target.BackfillRetained(events) {
					placement.Targets[targetID] = target
				}
			}
			state.Placements[placementID] = placement
		}
		return nil
	})
}

// slotEvents lists the completed starts and retirements signed on the target's
// slot, oldest first.
func (db *tenantTx) slotEvents(ctx context.Context, target releases.Target, decode SlotWork) ([]releases.SlotEvent, error) {
	const failure = "could not read the slot's completed instance work"
	rows, err := db.raw.Query(ctx, `
SELECT i.operation_id, i.authorized_action='RetireRevision', i.canonical_input
FROM step_signing_intents i
JOIN signed_envelopes USING (org_id,operation_id,step_no,sequence_no)
WHERE (i.org_id,i.target_id,i.resource_id)=($1,$2,$3) AND i.role='workload'
  AND i.authorized_action IN ('EnsureRevision','RetireRevision')
  AND EXISTS (SELECT FROM work_receipts r
              WHERE (r.org_id,r.operation_id,r.step_no,r.sequence_no)=(i.org_id,i.operation_id,i.step_no,i.sequence_no)
                AND r.phase='Completed' AND (i.authorized_action='EnsureRevision' OR r.result_code IS NULL))
ORDER BY i.resource_fence,i.operation_id,i.step_no,i.sequence_no`,
		db.org(), postgresID(target.Ref.TargetID), postgresID(target.ResourceID))
	if err != nil {
		return nil, databaseError(failure, err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (releases.SlotEvent, error) {
		var operation pgtype.UUID
		var retire bool
		var input []byte
		if err := row.Scan(&operation, &retire, &input); err != nil {
			return releases.SlotEvent{}, err
		}
		revision, ordinal, ok := decode(input, retire)
		if !ok {
			// Work that names no instance cannot count for or against one.
			return releases.SlotEvent{Operation: operation.Bytes, Retire: retire}, nil
		}
		return releases.SlotEvent{Revision: revision, Ordinal: ordinal, Operation: operation.Bytes, Retire: retire}, nil
	})
	return events, databaseError(failure, err)
}
