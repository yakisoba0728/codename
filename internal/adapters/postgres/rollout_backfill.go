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

// RouteWork reads the backends a signed route application names: each one's
// revision and workload target, with Unbound set on a backend bound to none. A
// route that removes names no backend. It reports false for input it cannot read.
type RouteWork func(input []byte) (backends []releases.RouteEvent, ok bool)

// BackfillRetained fills the restart ordinal and creating operation of the
// retained elements an earlier release wrote without them, from the slot's
// completed starts and retirements (failed-candidate follow-up ruling R-3). The
// worker stores a node receipt only after verifying it, so a stored completion
// is a verified one. Only targets that keep such an element are read.
func (store *Store) BackfillRetained(ctx context.Context, scope model.TenantScope, app work.ID, decode SlotWork, decodeRoute RouteWork) error {
	if decode == nil || decodeRoute == nil {
		return ErrTenantScope
	}
	return store.updateRollout(ctx, scope, app, func(db *tenantTx, state *releases.State) error {
		for placementID, placement := range state.Placements {
			for targetID, target := range placement.Targets {
				if !target.LegacyRetained() {
					continue
				}
				changed, err := db.backfillTarget(ctx, &target, decode, decodeRoute)
				if err != nil {
					return err
				}
				if changed {
					placement.Targets[targetID] = target
				}
			}
			state.Placements[placementID] = placement
		}
		return nil
	})
}

func (db *tenantTx) backfillTarget(ctx context.Context, target *releases.TargetState, decode SlotWork, decodeRoute RouteWork) (bool, error) {
	events, err := db.slotEvents(ctx, target.Target, decode)
	if err != nil {
		return false, err
	}
	routes, err := db.slotRoutes(ctx, events, decodeRoute)
	if err != nil {
		return false, err
	}
	return target.BackfillRetained(events, routes), nil
}

// slotRoutes lists the completed route applications signed in the operations
// that started instances on the slot, which show the revisions those operations
// sent traffic to.
func (db *tenantTx) slotRoutes(ctx context.Context, events []releases.SlotEvent, decode RouteWork) ([]releases.RouteEvent, error) {
	const failure = "could not read the slot's completed route work"
	var operations []pgtype.UUID
	for _, event := range events {
		operations = append(operations, pgtype.UUID{Bytes: event.Operation, Valid: true})
	}
	if len(operations) == 0 {
		return nil, nil
	}
	rows, err := db.raw.Query(ctx, `
SELECT i.operation_id, i.canonical_input
FROM step_signing_intents i
JOIN signed_envelopes USING (org_id,operation_id,step_no,sequence_no)
WHERE i.org_id=$1 AND i.operation_id=ANY($2) AND i.authorized_action='ApplyRoute'
  AND EXISTS (SELECT FROM work_receipts r
              WHERE (r.org_id,r.operation_id,r.step_no,r.sequence_no)=(i.org_id,i.operation_id,i.step_no,i.sequence_no)
                AND r.phase='Completed' AND r.result_code IS NULL)
ORDER BY i.operation_id,i.step_no,i.sequence_no`, db.org(), operations)
	if err != nil {
		return nil, databaseError(failure, err)
	}
	var routes []releases.RouteEvent
	var operation pgtype.UUID
	var input []byte
	_, err = pgx.ForEachRow(rows, []any{&operation, &input}, func() error {
		backends, ok := decode(input)
		if !ok {
			routes = append(routes, releases.RouteEvent{Operation: operation.Bytes, Unbound: true})
			return nil
		}
		for _, backend := range backends {
			backend.Operation = operation.Bytes
			routes = append(routes, backend)
		}
		return nil
	})
	return routes, databaseError(failure, err)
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
