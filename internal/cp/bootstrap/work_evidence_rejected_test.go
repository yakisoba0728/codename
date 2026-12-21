package bootstrap

import (
	"context"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// Only a later attempt of a non-build step with a signed predecessor looks for
// the node's rejection of it. Every other lease keeps its own attempt rule, so
// none of these reads the database.
func TestAttemptsReadRejectionsOnlyForReissuedSteps(t *testing.T) {
	for name, tc := range map[string]struct {
		attempt    uint32
		unsigned   bool
		action     work.ActionKind
		wantUnsign bool
	}{
		"first attempt":               {attempt: 1, unsigned: true, wantUnsign: true},
		"unsigned predecessors":       {attempt: 2, unsigned: true, wantUnsign: true},
		"a build's later attempt":     {attempt: 2, action: work.ActionRunBuild},
		"a build with no predecessor": {attempt: 3, unsigned: true, action: work.ActionRunBuild, wantUnsign: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := &workEvidence{action: tc.action, heldRetryEvidence: &postgres.HeldRetrySigningEvidence{},
				evidence: postgres.ManagedStepEvidence{Lease: ports.LeaseFence{Attempt: tc.attempt}, UnsignedPredecessors: tc.unsigned}}
			got, err := e.Attempts(context.Background())
			if err != nil || got.UnsignedPredecessors != tc.wantUnsign || got.Latest != (ports.SignedEnvelope{}) {
				t.Fatalf("attempts: %+v, %v", got, err)
			}
		})
	}
}
