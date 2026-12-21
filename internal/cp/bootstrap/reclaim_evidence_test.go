package bootstrap

import (
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

// The signer retires an instance an earlier run left only when the creating
// operation ended and nothing served, routed or already retired it.
func TestReclaimEvidenceNeedsAnEndedCreatorAndAnUnroutedInstance(t *testing.T) {
	f := newDiscardFixture(t)
	creator, other := restartEvidenceID(0x31), restartEvidenceID(0x32)
	candidate := retiredInstance{Revision: f.step.Revision}
	started := instanceEvent{Operation: creator, Instance: candidate, Completed: true}
	retired := instanceEvent{Operation: other, Instance: candidate, Retire: true, Verified: true}
	routes := func() postgres.DiscardRouteRecord {
		return postgres.DiscardRouteRecord{Server: f.server, Signed: [][]byte{f.route(t, f.backend(restartEvidenceID(0x17), f.step.Target))}}
	}
	for _, tc := range []struct {
		name    string
		history []instanceEvent
		phase   model.OperationPhase
		routed  bool
		routes  func(*postgres.DiscardRouteRecord)
		creator work.ID
		allowed bool
	}{
		{name: "failed creator", history: []instanceEvent{started}, phase: model.OperationFailed, allowed: true},
		{name: "cancelled creator", history: []instanceEvent{started}, phase: model.OperationCancelled, allowed: true},
		{name: "partially applied with routes", history: []instanceEvent{started}, phase: model.OperationPartiallyApplied, routed: true, allowed: true},
		{name: "partially applied without routes", history: []instanceEvent{started}, phase: model.OperationPartiallyApplied},
		{name: "succeeded creator", history: []instanceEvent{started}, phase: model.OperationSucceeded},
		{name: "creator still shifting", history: []instanceEvent{started}, phase: model.OperationShift},
		{name: "another operation's start", history: []instanceEvent{{Operation: other, Instance: candidate, Completed: true}}, phase: model.OperationFailed},
		{name: "start without a completed receipt", history: []instanceEvent{{Operation: creator, Instance: candidate}}, phase: model.OperationFailed},
		{name: "already retired", history: []instanceEvent{started, retired}, phase: model.OperationFailed},
		{name: "unverified retirement", history: []instanceEvent{started, {Operation: other, Instance: candidate, Retire: true}}, phase: model.OperationFailed, allowed: true},
		{name: "served before", history: []instanceEvent{started, {Operation: other, Instance: candidate}}, phase: model.OperationFailed},
		{name: "route names it", history: []instanceEvent{started}, phase: model.OperationFailed,
			routes: func(r *postgres.DiscardRouteRecord) {
				r.Signed = [][]byte{f.route(t, f.backend(f.step.Revision, f.step.Target))}
			}},
		{name: "open route work", history: []instanceEvent{started}, phase: model.OperationFailed,
			routes: func(r *postgres.DiscardRouteRecord) { r.Pending = true }},
		{name: "no server", history: []instanceEvent{started}, phase: model.OperationFailed,
			routes: func(r *postgres.DiscardRouteRecord) { r.Server = work.ID{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := routes()
			if tc.routes != nil {
				tc.routes(&r)
			}
			c := creator
			if tc.creator != (work.ID{}) {
				c = tc.creator
			}
			_, ok := reclaimEvidence(f.step, candidate, tc.history, c, tc.phase, tc.routed, r)
			if ok != tc.allowed {
				t.Fatalf("회수 허용 %t, 기대 %t", ok, tc.allowed)
			}
		})
	}
}
