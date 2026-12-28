package bootstrap

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/cp/signer"
	"github.com/codename-dev/codename/internal/domain/trust"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

const (
	connectorRole        = "cluster-connector"
	connectorHistoryPage = 64
	connectorHistoryMax  = 16 * connectorHistoryPage
)

var (
	errConnectorReadiness = fmt.Errorf("%w: %w: prepared connector workload has no sustained readiness", trust.ErrDenied, errcode.WORK002)
	// errSelectionPending holds selector work while an earlier signed shift has no terminal node report.
	errSelectionPending = fmt.Errorf("%w: %w: an earlier connector shift is unsettled", trust.ErrDenied, errcode.WORK002)
	// errSelectionUnknown holds it when shifts were signed but no verifiable completed report names the serving revision.
	errSelectionUnknown = fmt.Errorf("%w: %w: no verifiable report names the serving revision", trust.ErrDenied, errcode.RUN002)
)

func (s workEvidenceStore) kubernetesStep(ctx context.Context, tx *postgres.SigningStepTx, key ports.StepKey,
	run func(context.Context, signer.WorkTx) error) error {
	step, err := tx.KubernetesEvidence(ctx)
	if err != nil {
		return err
	}
	agent := tx.Agent(step.Agent)
	node, err := agent.Identity(ctx)
	if err != nil {
		return err
	}
	active, err := agent.SigningKey(ctx, s.keyID, uint64(key.TrustGeneration))
	if err != nil {
		return err
	}
	var retry postgres.HeldRetrySigningEvidence
	if len(step.Signature) == 0 {
		retry, err = tx.HeldRetryEvidence(ctx, step.ManagedStepEvidence)
		if err != nil {
			return err
		}
	}
	history := connectorHistory{ctx: ctx, ledger: tx, installation: s.installation, step: step,
		keys: map[connectorSigner][][ed25519.PublicKeySize]byte{}, approvedHeldRetry: retry.PriorAttempt != 0}
	input, raw, err := history.approvedInput()
	if err != nil {
		return err
	}
	view, err := newConnectorEvidence(tx, step, node, active, s.installation, input, raw)
	if err != nil {
		return err
	}
	view.retryVersions = s.retryVersions
	view.heldRetryEvidence = &retry
	return run(ctx, view)
}

func newConnectorEvidence(tx *postgres.SigningStepTx, step postgres.KubernetesStepEvidence, row postgres.AgentIdentityRow,
	key postgres.WorkSigningKeyRow, installation work.ID, input agentwire.SignerInput, raw []byte) (*workEvidence, error) {
	view, err := nodeWorkEvidence(tx, step.ManagedStepEvidence, row, key, installation, connectorRole, work.RoleClusterConnector, trust.Cluster)
	if err != nil {
		return nil, err
	}
	if retire := input.Action == work.ActionRetireRevision; retire != step.Retire || (!retire && input.Action != work.ActionEnsureRevision) {
		return nil, trust.ErrDenied
	}
	view.action, view.approvedInput, view.approvedBytes = input.Action, input, raw
	view.restoringRestart = step.RestartOrdinal != 0 && input.RestartOrdinal() != step.RestartOrdinal
	return view, nil
}

// connectorRevisionSpec is the one revision shape the product signs for a
// connector. The worker proposes it and the signer derives it again, each with
// the port, HTTP readiness and node labels of the selected revision.
func connectorRevisionSpec(service work.ID, selected postgres.PlacedRevision, replicas uint32,
	stage runtime.KubernetesRevisionStage, expected work.ID) (runtime.KubernetesRevisionSpec, error) {
	if selected.Port == 0 || selected.Port > 65535 || replicas == 0 || replicas > work.MaxKubernetesReplicas ||
		selected.Readiness != (work.HTTPReadiness{}) && !selected.Readiness.Valid() {
		return runtime.KubernetesRevisionSpec{}, errcode.WORK001
	}
	return runtime.KubernetesRevisionSpec{
		Stage: stage, ExpectedActiveRevisionID: expected, Ref: work.ResourceRef{ID: service}, RevisionID: selected.ID,
		Repository: selected.Repository, Digest: selected.ImageDigest, Port: uint16(selected.Port), Replicas: int32(replicas),
		RequiredNodeLabels: selected.RequiredNodeLabels, Readiness: runtime.KubernetesReadiness(selected.Readiness),
	}, nil
}

func selectedConnectorRevision(step postgres.KubernetesStepEvidence) postgres.PlacedRevision {
	return postgres.PlacedRevision{ID: step.Revision, Repository: step.Repository, ImageDigest: step.ImageDigest,
		Port: checkedEvidencePort(step.Port), RequiredNodeLabels: step.RequiredNodeLabels, Readiness: step.Readiness}
}

type connectorSigner struct {
	agent             work.ID
	trust, enrollment uint64
}

// connectorLedger reads the signer's own record of a connector resource: the
// works it signed, the node reports stored for them, and the keys it certified.
type connectorLedger interface {
	ConnectorIntents(ctx context.Context, step postgres.KubernetesStepEvidence, operation ports.ID, before uint64, limit int32) ([]postgres.ConnectorIntent, error)
	CertifiedKeys(ctx context.Context, agent ports.ID, trust, enrollment uint64) ([][ed25519.PublicKeySize]byte, error)
	ObservationFloor(ctx context.Context, step postgres.KubernetesStepEvidence) (ports.ID, uint64, uint64, error)
	PlacedRevision(ctx context.Context, step postgres.KubernetesStepEvidence, revision ports.ID) (postgres.PlacedRevision, error)
	ReadinessReports(ctx context.Context, prepared work.StepNumber, target ports.ID) ([]postgres.ReadinessReport, error)
	OperationPhase(ctx context.Context, operation work.ID) (string, error)
}

// connectorHistory reads what a connector resource serves from the node's own
// signed reports. Rows the worker can write only locate those reports.
type connectorHistory struct {
	ctx               context.Context
	ledger            connectorLedger
	installation      work.ID
	step              postgres.KubernetesStepEvidence
	keys              map[connectorSigner][][ed25519.PublicKeySize]byte
	approvedHeldRetry bool
}

type connectorReport uint8

const (
	reportOpen connectorReport = iota
	reportSucceeded
	reportFailed
	reportRejected
	reportReplaced
	reportForged
)

type connectorStep struct {
	operation work.ID
	step      uint32
}

func (h connectorHistory) approvedInput() (agentwire.SignerInput, []byte, error) {
	step := h.step
	if step.RestartOrdinal != 0 {
		return h.approvedRestart()
	}
	own, err := h.ownWork()
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	if step.Retire {
		switch {
		case own.mayRetire():
			return h.approvedRetirement(own)
		case own.mayDiscard() && h.proposesRevision(step.Revision):
			return h.approvedDiscard()
		}
		return h.approvedReclaim()
	}
	stage, expected := runtime.KubernetesPrepare, work.ID{}
	selected := selectedConnectorRevision(step)
	if own.prepared.Operation != (work.ID{}) {
		// The prior signed input already passed readiness. The retry proof in
		// Attempts binds that input and its resource fence to this exact step.
		if !own.selected && !h.approvedHeldRetry && len(step.Signature) == 0 && step.Limits.MinReady > 0 {
			if err := h.checkCandidateReadiness(own.prepared); err != nil {
				return agentwire.SignerInput{}, nil, err
			}
		}
		stage = runtime.KubernetesShift
		if expected, err = h.activeRevision(); err != nil {
			return agentwire.SignerInput{}, nil, err
		}
	}
	if own.prepared.Operation != (work.ID{}) && own.unverified {
		if selected, err = h.restoredRevision(own, expected); err != nil {
			return agentwire.SignerInput{}, nil, err
		}
	}
	spec, err := connectorRevisionSpec(step.Service, selected, step.Replicas, stage, expected)
	if err != nil {
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	}
	return agentwire.PrepareKubernetesRevision(spec, step.Namespace)
}

func (h connectorHistory) checkCandidateReadiness(prepared postgres.ConnectorIntent) error {
	step := h.step
	trustGeneration := uint64(step.Lease.Key.TrustGeneration)
	if prepared.Trust != trustGeneration || prepared.Enrollment != step.Enrollment || prepared.Agent != step.Agent {
		return errConnectorReadiness
	}
	session, _, floor, err := h.ledger.ObservationFloor(h.ctx, step)
	if errors.Is(err, postgres.ErrNotFound) || err == nil && floor == 0 {
		return errConnectorReadiness
	}
	if err != nil {
		return err
	}
	receipt, err := agentwire.DecodeCommittedReceipt(prepared.SigningBytes, prepared.Signature)
	if err != nil || session == (work.ID{}) {
		return errConnectorReadiness
	}
	want := readyCandidate{
		Operation: prepared.Operation, Agent: step.Agent, Resource: step.Service, Revision: step.Revision,
		Prepared: work.StepNumber(prepared.Step), WorkDigest: work.Digest(receipt.WorkDigest), ImageDigest: step.ImageDigest,
		Generation: work.Generation(step.Generation), Connector: true, Session: session, ObservationFloor: floor,
	}
	reports, err := h.ledger.ReadinessReports(h.ctx, want.Prepared, step.Target)
	if err != nil {
		return err
	}
	keys := h.keys[connectorSigner{agent: step.Agent, trust: trustGeneration, enrollment: step.Enrollment}]
	now := time.Now()
	for _, key := range keys {
		if _, ready := sustainedReadiness(reports, key, want, step.Limits.MinReady, now); ready {
			return nil
		}
	}
	return errConnectorReadiness
}

// restoredRevision is the revision a failed check of this operation's shift
// returns the selector to: the one the shift replaced, while the selector
// still holds the approved revision.
func (h connectorHistory) restoredRevision(own operationWork, selected work.ID) (postgres.PlacedRevision, error) {
	if own.shiftFence == 0 || own.replaced == (work.ID{}) || selected != h.step.Revision {
		return postgres.PlacedRevision{}, trust.ErrDenied
	}
	placed, err := h.ledger.PlacedRevision(h.ctx, h.step, own.replaced)
	if errors.Is(err, postgres.ErrNotFound) {
		return placed, trust.ErrDenied
	}
	return placed, err
}

// approvedRetirement removes the revision this operation's shift left
// draining: the one it replaced, or after a failed check only once the
// selector went back to that one, the approved revision.
func (h connectorHistory) approvedRetirement(own operationWork) (agentwire.SignerInput, []byte, error) {
	step := h.step
	active, err := h.activeRevision()
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	retired, serving := own.replaced, step.Revision
	if own.unverified {
		retired, serving = step.Revision, own.replaced
	}
	if active != serving {
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	}
	return agentwire.PrepareKubernetesRetirement(step.Service, retired, step.Namespace, step.Limits.DrainTimeout)
}

// approvedDiscard removes this operation's own candidate that failed before
// any shift of it was signed (failed-candidate ruling R-5, S-1 to S-4). The
// last completed shift must name another revision, and no shift may be open,
// which activeRevision settles. The node refuses a revision a selector names.
func (h connectorHistory) approvedDiscard() (agentwire.SignerInput, []byte, error) {
	step := h.step
	active, err := h.activeRevision()
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	if active == step.Revision {
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	}
	return agentwire.PrepareKubernetesRetirement(step.Service, step.Revision, step.Namespace, step.Limits.DrainTimeout)
}

// proposesRevision reports that the retirement the worker proposed names the
// revision.
func (h connectorHistory) proposesRevision(revision work.ID) bool {
	proposed, err := proposedRetirement(h.step.Input)
	return err == nil && proposed.Revision == revision
}

// approvedReclaim removes a revision an earlier operation prepared and left
// behind (failed-candidate ruling R-4, S-1 to S-4). That operation completed a
// Prepare of it, has ended, and neither it nor any other signed a shift of the
// revision. The last verified completed shift must name another revision and
// none may be open. The node refuses a revision a selector names.
func (h connectorHistory) approvedReclaim() (agentwire.SignerInput, []byte, error) {
	step := h.step
	proposed, err := proposedRetirement(step.Input)
	if err != nil || proposed.Revision == (work.ID{}) {
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	}
	var creator work.ID
	err = h.each(work.ID{}, func(row postgres.ConnectorIntent, revision agentwire.ConnectorRevision) (bool, error) {
		if revision.Revision != proposed.Revision {
			return false, nil
		}
		switch report := h.report(row); {
		case revision.Stage == runtime.KubernetesShift:
			return false, trust.ErrDenied
		case revision.Stage != runtime.KubernetesPrepare:
		case report == reportForged:
			return false, trust.ErrDenied
		case report != reportSucceeded && report != reportFailed:
		case creator != (work.ID{}) && creator != row.Operation:
			return false, trust.ErrDenied
		default:
			creator = row.Operation
		}
		return false, nil
	})
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	if creator == (work.ID{}) || creator == work.ID(step.Lease.Key.OperationID) {
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	}
	phase, err := h.ledger.OperationPhase(h.ctx, creator)
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	switch model.OperationPhase(phase) {
	case model.OperationFailed, model.OperationCancelled, model.OperationPartiallyApplied:
	case model.OperationQueued, model.OperationResolve, model.OperationBuild, model.OperationPublish,
		model.OperationPrepare, model.OperationVerify, model.OperationShift, model.OperationDrain,
		model.OperationRetryWait, model.OperationCancelling, model.OperationSucceeded, model.OperationHeld:
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	default:
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	}
	active, err := h.activeRevision()
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	if active == proposed.Revision {
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	}
	return agentwire.PrepareKubernetesRetirement(step.Service, proposed.Revision, step.Namespace, step.Limits.DrainTimeout)
}

func (h connectorHistory) approvedRestart() (agentwire.SignerInput, []byte, error) {
	step := h.step
	active, err := h.activeRevision()
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	if active == (work.ID{}) || active != step.Revision || step.Retire {
		return agentwire.SignerInput{}, nil, trust.ErrDenied
	}
	ordinal, err := h.restartOrdinal()
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	spec, err := connectorRevisionSpec(step.Service, selectedConnectorRevision(step), step.Replicas, runtime.KubernetesRestart, active)
	if err != nil {
		return agentwire.SignerInput{}, nil, err
	}
	spec.RestartOrdinal = ordinal
	return agentwire.PrepareKubernetesRevision(spec, step.Namespace)
}

func (h connectorHistory) restartOrdinal() (uint64, error) {
	step := h.step
	next := step.RestartOrdinal
	var previous uint64
	var known bool
	key := step.Lease.Key
	err := h.each(work.ID{}, func(row postgres.ConnectorIntent, revision agentwire.ConnectorRevision) (bool, error) {
		if revision.Revision != step.Revision || revision.Stage == runtime.KubernetesPrepare ||
			(revision.Stage == runtime.KubernetesShift && revision.Expected == revision.Revision) {
			return false, nil
		}
		sameOperation := row.Operation == work.ID(key.OperationID)
		if sameOperation && row.Step < uint32(key.Step) && revision.Stage == runtime.KubernetesRestart &&
			revision.Ordinal == step.PreviousOrdinal {
			return false, trust.ErrDenied
		}
		report := h.report(row)
		if report == reportSucceeded {
			previous, known = revision.Ordinal, true
			return true, nil
		}
		switch report {
		case reportFailed, reportRejected:
			if revision.Stage == runtime.KubernetesRestart && sameOperation &&
				row.Step < uint32(key.Step) && revision.Ordinal == step.RestartOrdinal {
				next = step.PreviousOrdinal
			}
			return false, nil
		case reportOpen:
			return false, errSelectionPending
		case reportReplaced, reportForged, reportSucceeded:
			return false, trust.ErrDenied
		}
		return false, trust.ErrDenied
	})
	if err != nil {
		return 0, err
	}
	if !known || previous != step.PreviousOrdinal {
		return 0, trust.ErrDenied
	}
	return next, nil
}

// operationWork is what this operation's verified reports established for the
// approved revision: its candidate, the revision its shift moved the selector
// from, a check of that selector which failed, and a shift back from it.
type operationWork struct {
	prepared                       postgres.ConnectorIntent
	selected, unverified, restored bool
	// attempted is a Prepare the node completed, with or without a failure
	// code. shifted is any shift of the approved revision this operation
	// signed, whatever became of it.
	attempted, shifted                     bool
	shiftFence, servingFence, failureFence uint64
	replaced                               work.ID
}

// mayDiscard reports a candidate that may have been left behind and was never
// handed to a selector by this operation.
func (o operationWork) mayDiscard() bool {
	return o.attempted && !o.shifted
}

func (o operationWork) mayRetire() bool {
	return o.shiftFence > 0 && o.replaced != (work.ID{}) &&
		(o.servingFence > o.shiftFence && !o.restored || o.unverified && o.restored)
}

// ownWork reads what this operation completed for the approved revision. A
// check is a shift that expects the revision it selects. The step being
// signed does not speak for itself, and a check that succeeded outweighs an
// attempt of it that failed.
func (h connectorHistory) ownWork() (operationWork, error) {
	var own operationWork
	returned := make(map[work.ID]uint64)
	key := h.step.Lease.Key
	current := connectorStep{work.ID(key.OperationID), uint32(key.Step)}
	err := h.each(current.operation, func(row postgres.ConnectorIntent, revision agentwire.ConnectorRevision) (bool, error) {
		own.record(h.step.Revision, current, row, revision, h.report(row), returned)
		return false, nil
	})
	own.unverified = own.failureFence > own.shiftFence && own.servingFence <= own.shiftFence
	own.restored = own.shiftFence > 0 && returned[own.replaced] > max(own.shiftFence, own.failureFence)
	return own, err
}

// record folds one connector row of the operation into what it completed.
func (o *operationWork) record(approved work.ID, current connectorStep, row postgres.ConnectorIntent,
	revision agentwire.ConnectorRevision, report connectorReport, returned map[work.ID]uint64) {
	succeeded := report == reportSucceeded
	if revision.Stage == runtime.KubernetesShift && revision.Revision == approved {
		o.shifted = true
	}
	switch {
	case revision.Stage == runtime.KubernetesPrepare:
		if revision.Revision == approved && (succeeded || report == reportFailed) {
			o.attempted = true
		}
		if o.prepared.Operation == (work.ID{}) && succeeded && revision.Revision == approved {
			o.prepared = row
		}
	case revision.Stage != runtime.KubernetesShift:
	case revision.Revision != approved:
		if succeeded && revision.Expected == approved {
			returned[revision.Revision] = max(returned[revision.Revision], row.Fence)
		}
	case revision.Expected != revision.Revision:
		if succeeded && o.shiftFence == 0 {
			o.selected, o.shiftFence, o.replaced = true, row.Fence, revision.Expected
		}
	case (connectorStep{row.Operation, row.Step}) != current:
		o.recordServingCheck(row.Fence, report)
	}
}

func (o *operationWork) recordServingCheck(fence uint64, report connectorReport) {
	switch report {
	case reportSucceeded:
		o.selected = true
		o.servingFence = max(o.servingFence, fence)
	case reportFailed, reportRejected:
		o.failureFence = max(o.failureFence, fence)
	case reportOpen, reportReplaced, reportForged:
	}
}

// activeRevision returns the revision of the last shift that succeeded. It is
// zero only when every shift signed for the resource is known to have failed,
// which includes a resource that never had one.
//
// The node runs a step again only after it rejected it, so the latest attempt
// of a step speaks for the step, and an unanswered attempt is still open
// unless an earlier attempt of that step completed. An identity that replaced
// another does not know what the other answered, so an open attempt above a
// report of the former identity holds whatever that report says.
func (h connectorHistory) activeRevision() (work.ID, error) {
	active, unresolved, err := h.scanActiveRevision()
	if unresolved != nil && (errors.Is(err, errSelectionPending) || errors.Is(err, errSelectionUnknown)) {
		adopted, found, verifyErr := h.adoptedConnectorBaseline(*unresolved)
		if verifyErr != nil {
			return work.ID{}, verifyErr
		}
		if found {
			return adopted, nil
		}
	}
	return active, err
}

func (h connectorHistory) scanActiveRevision() (work.ID, *postgres.ConnectorIntent, error) {
	var active work.ID
	var open *connectorStep
	var unresolved *postgres.ConnectorIntent
	settled := map[connectorStep]bool{}
	key := h.step.Lease.Key
	err := h.each(work.ID{}, func(row postgres.ConnectorIntent, revision agentwire.ConnectorRevision) (bool, error) {
		at := connectorStep{row.Operation, row.Step}
		if revision.Stage != runtime.KubernetesShift || at == (connectorStep{work.ID(key.OperationID), uint32(key.Step)}) || settled[at] {
			return false, nil
		}
		if open != nil && *open != at {
			return false, errSelectionPending
		}
		switch h.report(row) {
		case reportSucceeded:
			active, open = revision.Revision, nil
			return true, nil
		case reportFailed:
			settled[at], open = true, nil
			return false, nil
		case reportRejected:
			if open != nil {
				return false, errSelectionPending
			}
			settled[at] = true
			return false, nil
		case reportOpen:
			if unresolved == nil {
				unresolved = &row
			}
			open = &at
			return false, nil
		case reportReplaced:
			if open != nil {
				return false, errSelectionPending
			}
			unresolved = &row
			return false, errSelectionUnknown
		case reportForged:
			return false, trust.ErrDenied
		default:
			return false, trust.ErrDenied
		}
	})
	if err == nil && open != nil {
		err = errSelectionPending
	}
	return active, unresolved, err
}

// firstBinding reports whether a SHIFT of the resource completed with a report
// a certified key of the current connector verifies. Open, failed, rejected
// and replaced shifts prove nothing; a forged report denies.
func (h connectorHistory) firstBinding() (bool, error) {
	var bound bool
	err := h.each(work.ID{}, func(row postgres.ConnectorIntent, revision agentwire.ConnectorRevision) (bool, error) {
		if revision.Stage != runtime.KubernetesShift {
			return false, nil
		}
		switch h.report(row) {
		case reportSucceeded:
			bound = true
			return true, nil
		case reportForged:
			return false, trust.ErrDenied
		case reportOpen, reportFailed, reportRejected, reportReplaced:
			return false, nil
		}
		return false, nil
	})
	if errors.Is(err, errSelectionUnknown) {
		return false, nil
	}
	return bound, err
}

func (h connectorHistory) adoptedConnectorBaseline(prior postgres.ConnectorIntent) (work.ID, bool, error) {
	ledger, ok := h.ledger.(interface {
		ConnectorBaseline(context.Context, postgres.KubernetesStepEvidence) (postgres.TransitionBaseline, error)
		ConnectorBaselineReview(context.Context, postgres.KubernetesStepEvidence, postgres.TransitionBaseline) (postgres.TransitionReview, error)
		UseTransitionBaseline(postgres.TransitionBaseline) error
	})
	if !ok {
		return work.ID{}, false, nil
	}
	step := h.step
	baseline, err := ledger.ConnectorBaseline(h.ctx, step)
	if errors.Is(err, postgres.ErrNotFound) {
		return work.ID{}, false, nil
	}
	if err != nil {
		return work.ID{}, false, err
	}
	e := baseline.Evidence
	if e.Operation != prior.Operation || e.Fence != prior.Fence ||
		e.PreviousAgent != prior.Agent || e.Generation != prior.Generation || e.PreviousWork != prior.Digest ||
		e.Agent != step.Agent || e.Target != step.Target || e.Resource != step.Service ||
		e.Application != step.Application || e.Placement != step.Placement ||
		e.Scope.InstallationID != h.installation || e.Scope.OrganizationID != step.Lease.Key.OrganizationID ||
		e.Scope.ProjectID != step.Project || e.Scope.EnvironmentID != step.Environment ||
		e.Trust != uint64(step.Lease.Key.TrustGeneration) || e.Enrollment != step.Enrollment {
		return work.ID{}, false, errSelectionUnknown
	}
	input, err := ledger.ConnectorBaselineReview(h.ctx, step, baseline)
	if err != nil {
		return work.ID{}, false, err
	}
	seen, err := verifyTransitionReview(input)
	if err != nil || seen.Revision != e.Revision {
		return work.ID{}, false, errSelectionUnknown
	}
	if _, err := h.ledger.PlacedRevision(h.ctx, step, e.Revision); err != nil {
		return work.ID{}, false, err
	}
	if err := ledger.UseTransitionBaseline(baseline); err != nil {
		return work.ID{}, false, err
	}
	return e.Revision, true, nil
}

func (h connectorHistory) each(operation work.ID, visit func(postgres.ConnectorIntent, agentwire.ConnectorRevision) (bool, error)) error {
	before := h.step.Fence
	for read := 0; read < connectorHistoryMax; read += connectorHistoryPage {
		rows, err := h.ledger.ConnectorIntents(h.ctx, h.step, operation, before, connectorHistoryPage)
		if err != nil {
			return err
		}
		for _, row := range rows {
			revision, err := agentwire.ReadConnectorRevision(row.Input)
			if err != nil || revision.Service != h.step.Service || revision.Namespace != h.step.Namespace {
				return trust.ErrDenied
			}
			stop, err := visit(row, revision)
			if stop || err != nil {
				return err
			}
			before = row.Fence
		}
		if len(rows) < connectorHistoryPage {
			return nil
		}
	}
	return errSelectionUnknown
}

// report classifies the terminal node report stored for a signed work. The
// worker stores the row, so it settles the work only once a key the signer
// certified for the work's identity verifies it; a row no such key verifies
// leaves the work open. A verified report of an identity that no longer holds
// the step, once its stored phase matches, settles its work but names no
// revision for the step.
func (h connectorHistory) report(row postgres.ConnectorIntent) connectorReport {
	if row.Phase == "" {
		return reportOpen
	}
	step := h.step
	signer := connectorSigner{agent: row.Agent, trust: row.Trust, enrollment: row.Enrollment}
	keys, read := h.keys[signer]
	if !read {
		var err error
		if keys, err = h.ledger.CertifiedKeys(h.ctx, row.Agent, row.Trust, row.Enrollment); err != nil {
			return reportForged
		}
		h.keys[signer] = keys
	}
	if len(keys) == 0 {
		return reportOpen
	}
	r, ok := settledReceipt(receiptScope{
		Installation: h.installation, Organization: step.Lease.Key.OrganizationID, Project: step.Project, Environment: step.Environment,
		Resource: step.Resource, Target: step.Target, Agent: row.Agent, Role: work.RoleClusterConnector, Cluster: true,
	}, keys, row.Input, row.SigningBytes, row.Signature)
	if !ok || r.OperationId != row.Operation.String() || r.Step != row.Step || r.ResourceFence != row.Fence ||
		r.TrustGeneration != row.Trust || r.EnrollmentGeneration != row.Enrollment {
		return reportForged
	}
	rejected := r.ReceiptPhase == agentwire.Rejected && row.Phase == "Rejected"
	switch {
	case !rejected && (r.ReceiptPhase != agentwire.Completed || row.Phase != "Completed"):
		return reportForged
	case row.Agent != step.Agent:
		return reportReplaced
	case rejected:
		return reportRejected
	case succeeded(r):
		return reportSucceeded
	default:
		return reportFailed
	}
}
