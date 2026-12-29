package bootstrap

import (
	"context"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/trust"
	"github.com/codename-dev/codename/internal/platform/work"
)

// removing gathers the signer's evidence for retiring a slot a live scale-down
// removes. The slot's instance is the one the placement serves, so the Drain
// is signed only once this operation's route work has completed on every
// approved route without naming that instance, and no route work is open
// (docs/design/rulings/docker-scale-down.md). Every fact comes from signed
// route work and node-signed completions, not from the worker's rollout state.
func (s workEvidenceStore) removing(ctx context.Context, tx *postgres.SigningStepTx,
	evidence postgres.ManagedStepEvidence) (retiredInstance, error) {
	proposed, err := proposedRetirement(evidence.Input)
	removed := retiredInstance{Revision: evidence.Revision, Ordinal: evidence.RestartOrdinal}
	if err != nil || proposed != removed || !evidence.RemovedSlot() || !evidence.CurrentAuthority {
		return retiredInstance{}, trust.ErrDenied
	}
	shifts, err := approvedRouteSet(ctx, tx, evidence)
	if err != nil || evidence.Stop && len(shifts) != 0 {
		return retiredInstance{}, trust.ErrDenied
	}
	if len(shifts) == 0 {
		return checkUnroutedRemoval(ctx, tx, evidence, removed)
	}
	if err := tx.LockDiscardRoutes(ctx, shifts); err != nil {
		return retiredInstance{}, err
	}
	routes, err := tx.DiscardRoutes(ctx, evidence.Target, shifts)
	if err != nil {
		return retiredInstance{}, err
	}
	for _, shift := range shifts {
		served, err := tx.LastCompletedRoute(ctx, shift)
		if err != nil {
			return retiredInstance{}, err
		}
		if !served.Found || served.Prior.Operation != work.ID(evidence.Lease.Key.OperationID) {
			return retiredInstance{}, trust.ErrDenied
		}
		succeeded, err := s.verifyRouteTerminal(ctx, tx, evidence.Lease.Key.TrustGeneration, evidence.Lease.Key.OrganizationID,
			evidence.Project, evidence.Environment, shift.ID, served.Prior)
		if err != nil || !succeeded {
			return retiredInstance{}, trust.ErrDenied
		}
		routes.Served = append(routes.Served, served.Prior.Receipt.Input)
	}
	if !routesClearOfRemovedSlot(routes, evidence) {
		return retiredInstance{}, trust.ErrDenied
	}
	return removed, nil
}

func checkUnroutedRemoval(ctx context.Context, tx *postgres.SigningStepTx, evidence postgres.ManagedStepEvidence, removed retiredInstance) (retiredInstance, error) {

	// The approval recorded no route, but a route may have been attached
	// since: re-read the live routes in this transaction and sign only if
	// there is still none that could name the slot.
	live, err := tx.LiveRouteCount(ctx, evidence)
	if err != nil {
		return retiredInstance{}, err
	}
	if !emptyRouteSetSigns(0, live) {
		return retiredInstance{}, trust.ErrDenied
	}
	return removed, nil

}

// routesClearOfRemovedSlot decides whether no signed or served route work
// could still send requests to the removed slot's instance. Open route work
// leaves the question undecided, so it denies.
func routesClearOfRemovedSlot(routes postgres.DiscardRouteRecord, step postgres.ManagedStepEvidence) bool {
	if routes.Pending || routes.Server == (work.ID{}) || len(routes.Served) == 0 {
		return false
	}
	for _, raw := range routes.Signed {
		if routeNames(raw, step.Revision, step.Target, routes.Server, true) {
			return false
		}
	}
	for _, raw := range routes.Served {
		if routeNames(raw, step.Revision, step.Target, routes.Server, true) {
			return false
		}
	}
	return true
}

// emptyRouteSetSigns decides whether an empty approved route set may sign: only
// while the service still has no live route, which closes the gap between
// approval and signing.
func emptyRouteSetSigns(approved, live int) bool {
	return approved == 0 && live == 0
}
