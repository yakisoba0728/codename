package postgres

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5/pgtype"
)

func lifecycleFixture() (*dockerLifecycle, releases.State, sqlgen.ReadDeployPlacementsRow) {
	rev := releases.Revision{ID: work.ID{1}, Digest: work.Digest{2}}
	id := work.ID{3}
	p := sqlgen.ReadDeployPlacementsRow{ID: postgresID(id), ActiveRevisionID: postgresID(rev.ID),
		LastHealthyRevisionID: postgresID(rev.ID), DesiredReplicas: 2, PGeneration: 4, GRuntime: "docker", Availability: "replicated"}
	l := &dockerLifecycle{Application: work.ID{5}, Image: rev.Digest, Generation: 4, Stop: true, Issued: 8}
	placement := releases.PlacementState{LastHealthy: rev, Targets: map[work.ID]releases.TargetState{}}
	for _, n := range []byte{1, 2} {
		slot := dockerLifecycleSlot{Slot: int32(n), Assignment: work.ID{10, n}, Reservation: work.ID{11, n},
			Host: work.ID{12, n}, Target: work.ID{13, n}, Agent: work.ID{14, n}}
		l.Slots = append(l.Slots, slot)
		placement.Targets[slot.Target] = releases.TargetState{
			Target: releases.Target{ResourceID: slot.Assignment, HostID: slot.Host,
				Ref: work.TargetRef{Kind: work.RuntimeDocker, AgentID: slot.Agent, TargetID: slot.Target}},
			Serving: rev, AppliedOrdinal: uint64(n),
		}
	}
	return l, releases.State{Run: &releases.Run{Status: releases.Successful}, Placements: map[work.ID]releases.PlacementState{id: placement}}, p
}

func TestDockerStopReviewBindsAssignmentsAndRejectsAmbiguousTargets(t *testing.T) {
	l, state, p := lifecycleFixture()
	if n, err := l.validate(state, p, 2); err != nil || n != 2 || l.Slots[0].Ordinal != 1 || l.Slots[1].Ordinal != 2 {
		t.Fatalf("review did not capture every serving instance: %d %v %+v", n, err, l.Slots)
	}
	for name, mutate := range map[string]func(*dockerLifecycle, *releases.State, *sqlgen.ReadDeployPlacementsRow){
		"pending": func(_ *dockerLifecycle, s *releases.State, _ *sqlgen.ReadDeployPlacementsRow) {
			s.Run.Status = releases.Pending
		},
		"unknown": func(_ *dockerLifecycle, s *releases.State, _ *sqlgen.ReadDeployPlacementsRow) {
			s.Run.Status = releases.EffectUnknown
		},
		"no live assignments": func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) { l.Slots = nil },
		"wrong count":         func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) { l.Desired = 1 },
		"wrong image":         func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) { l.Image[0]++ },
		"wrong slot":          func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) { l.Slots[1].Slot = 1 },
		"wrong assignment": func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) {
			l.Slots[0].Assignment[1]++
		},
		"wrong agent": func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) { l.Slots[0].Agent[1]++ },
		"missing reservation": func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) {
			l.Slots[0].Reservation = work.ID{}
		},
		"same host": func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) {
			l.Slots[0].Host = l.Slots[1].Host
		},
		"unissued ordinal": func(l *dockerLifecycle, _ *releases.State, _ *sqlgen.ReadDeployPlacementsRow) { l.Issued = 1 },
		"changed serving revision": func(_ *dockerLifecycle, _ *releases.State, p *sqlgen.ReadDeployPlacementsRow) {
			p.ActiveRevisionID = postgresID(work.ID{9})
		},
		"retained instance": func(l *dockerLifecycle, s *releases.State, p *sqlgen.ReadDeployPlacementsRow) {
			targets := s.Placements[p.ID.Bytes].Targets
			target := targets[l.Slots[0].Target]
			target.Retained = []releases.RetainedInstance{{Revision: target.Serving}}
			targets[l.Slots[0].Target] = target
		},
	} {
		l, s, p := lifecycleFixture()
		mutate(l, &s, &p)
		if _, err := l.validate(s, p, 2); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	if _, err := l.validate(state, p, 1); err == nil {
		t.Fatal("unavailable occupied host")
	}
}

func stopReview(t *testing.T, l *dockerLifecycle) deploy.Review {
	t.Helper()
	snapshot := deploy.Snapshot{Desired: deploy.Vector{Image: l.Image}, Steps: []deploy.Step{
		{Stage: deploy.Prepare, EffectDigest: work.Digest{2}}, {Stage: deploy.Shift, EffectDigest: work.Digest{3}},
		{Stage: deploy.Drain, EffectDigest: work.Digest{4}},
	}}
	if err := l.bind(&snapshot); err != nil {
		t.Fatal(err)
	}
	review, err := deploy.Analyze(snapshot.Base, snapshot.Desired, snapshot.Steps)
	if err != nil {
		t.Fatal(err)
	}
	return review
}

func TestDockerLifecycleBindsTheDestructiveDrainToItsPlan(t *testing.T) {
	l, state, p := lifecycleFixture()
	if _, err := l.validate(state, p, 2); err != nil {
		t.Fatal(err)
	}
	rev := state.Placements[p.ID.Bytes].LastHealthy
	review := stopReview(t, l)
	if len(review.Steps) != 1 || review.Steps[0].Stage != deploy.Drain || review.Risk != model.RiskDestructive ||
		!review.Irreversible || !review.Steps[0].Interrupts || !review.Steps[0].MayLoseData {
		t.Fatalf("incomplete stop review: %+v", review)
	}
	changed := *l
	changed.Slots = append([]dockerLifecycleSlot(nil), l.Slots...)
	changed.Slots[0].Reservation[0]++
	if sameDockerLifecycle(l, &changed) || stopReview(t, &changed).Steps[0].EffectDigest == review.Steps[0].EffectDigest {
		t.Fatal("approval survived a replaced reservation")
	}
	snapshot := deploy.Snapshot{Desired: deploy.Vector{Image: l.Image, Routes: map[work.ID]deploy.RouteVersion{{8}: {Generation: 1}}}}
	if err := l.bind(&snapshot); !errors.Is(err, errcode.REQ006) {
		t.Fatalf("routed lifecycle: %v", err)
	}
	row := sqlgen.LoadScopedHeldDeploymentRow{SubjectID: postgresID(l.Application)}
	record := storedDeployment{Intent: deploymentIntent{Revision: rev.ID, Placements: []pgtype.UUID{p.ID}, Lifecycle: l}, Review: review}
	decode := func(input string, r storedDeployment) error {
		t.Helper()
		var err error
		row.TypedInput = []byte(fmt.Sprintf(`{"baseGeneration":7,"placementRef":"%s"%s}`, work.ID(p.ID.Bytes), input))
		row.SanitizedDiff, err = json.Marshal([]storedDeployment{r})
		if err != nil {
			t.Fatal(err)
		}
		_, err = decodeScaleLifecycle(row, rev)
		return err
	}
	const stop = `,"replicas":0`
	if err := decode(stop, record); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"", `,"replicas":null`, `,"replicas":1`, `,"replicas":-1`} {
		if err := decode(input, record); !errors.Is(err, errcode.PLAN003) {
			t.Fatalf("unexpected input %q: %v", input, err)
		}
	}
	reversible := record
	reversible.Review.Irreversible = false
	if err := decode(stop, reversible); !errors.Is(err, errcode.PLAN003) {
		t.Fatalf("reversible stop: %v", err)
	}
	record.Intent.Lifecycle = nil
	if err := decode(stop, record); !errors.Is(err, errcode.PLAN003) {
		t.Fatalf("unreviewed stop: %v", err)
	}
}

func TestDockerLifecycleOnlyReplaysAnApprovedSuffix(t *testing.T) {
	l, state, p := lifecycleFixture()
	if _, err := l.validate(state, p, 2); err != nil {
		t.Fatal(err)
	}
	var slots []sqlgen.ReadAssignmentReservationsRow
	var targets []releases.Target
	members := map[work.ID]uint64{}
	for _, s := range l.Slots {
		slots = append(slots, sqlgen.ReadAssignmentReservationsRow{Slot: s.Slot, ID: postgresID(s.Assignment), ReservationID: postgresID(s.Reservation), TargetID: postgresID(s.Target), ServerID: postgresID(s.Host)})
		target := state.Placements[p.ID.Bytes].Targets[s.Target].Target
		target.Removed = true
		targets = append(targets, target)
		members[s.Target] = s.Ordinal
	}
	if err := l.checkApprovedSlots(slots[1:], targets[1:], members); err != nil {
		t.Fatal(err)
	}
	if err := l.checkApprovedSlots(slots[:1], targets[:1], members); err == nil {
		t.Fatal("skipped the wrong slot")
	}
	members[l.Slots[1].Target]++
	if err := l.checkApprovedSlots(slots[1:], targets[1:], members); err == nil {
		t.Fatal("changed the applied ordinal")
	}
	l.Stop, l.Desired = false, 2
	targets[0].Removed, targets[1].Removed = false, false
	l.Slots[1].Serving = false
	members[l.Slots[1].Target] = l.Issued + 1
	if err := l.checkApprovedSlots(slots, targets, members); err != nil {
		t.Fatalf("resume retry: %v", err)
	}
	members[l.Slots[0].Target] = l.Issued + 1
	if err := l.checkApprovedSlots(slots, targets, members); err == nil {
		t.Fatal("changed a serving slot during a resume retry")
	}
}

func TestDockerStopCannotSettleWithoutRetirementEvidence(t *testing.T) {
	l, state, p := lifecycleFixture()
	placement := state.Placements[p.ID.Bytes]
	revision := placement.LastHealthy
	deployment := releases.Deployment{PlacementID: p.ID.Bytes, Revision: revision}
	state.Run.Plan.Stop, state.Run.Plan.OperationID = true, work.ID{7}
	for _, slot := range l.Slots {
		target := placement.Targets[slot.Target].Target
		target.Removed = true
		deployment.Targets = append(deployment.Targets, target)
		current := &releases.Command{Token: releases.Token{Phase: releases.Drain, OperationID: state.Run.Plan.OperationID,
			Resource: work.ResourceRef{ID: slot.Assignment}, Target: target.Ref}, Remove: true, Retiring: revision}
		if canSettleRevokedRetirement(&releases.Run{Current: current}, current.Token) {
			t.Fatal("revocation proves no removal")
		}
		state.Run.Results = append(state.Run.Results, releases.Result{Token: current.Token, Effect: releases.Succeeded})
		state.Run.Progress = append(state.Run.Progress, releases.TargetProgress{PlacementID: p.ID.Bytes, Target: target.Ref, Phase: releases.Drain, Effect: releases.Succeeded})
	}
	state.Run.Plan.Deployments = []releases.Deployment{deployment}
	if stoppedRollout(state) {
		t.Fatal("serving targets remain")
	}
	clear(placement.Targets)
	if !stoppedRollout(state) {
		t.Fatal("all drains are confirmed")
	}
	state.Run.Results[1].Effect = releases.Unknown
	if stoppedRollout(state) {
		t.Fatal("unknown receipt")
	}
	if phase, _, terminal := rolloutOperationStatus(&releases.Run{Plan: state.Run.Plan, Status: releases.Pending}); terminal || phase != model.OperationDrain {
		t.Fatalf("initial stop phase %s, terminal=%t", phase, terminal)
	}
}
