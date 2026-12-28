//go:build linux && deploy && integration

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestE2E03(t *testing.T) {
	t.Run("GitHub", testApprovedGitHub)
	t.Run("ExternalCI", testExternalCI)
}

func testApprovedGitHub(t *testing.T) {
	r, app, op := deployApprovedGit(t)
	// This joins the observed source/ref/commit to the enrolled builder's verified receipt,
	// approved artifact and live workload revision. The webhook replays must leave it unchanged.
	approved := r.builderImageEvidence(t, app, op)
	api := r.localPublicWebhook(t)
	r.checkWebhookAdvisories(t, api)
	if current := r.builderImageEvidence(t, app, op); current != approved {
		t.Fatal("webhook replay changed the recorded serving digest")
	}
	r.checkApprovedPush(t, api, app, op)
	assertRoleCanaries(t, r.fullStack)
}

func (s *fullStack) waitProductOperation(t *testing.T, id server.UID, phase server.OperationPhase) server.Operation {
	t.Helper()
	defer func() {
		if t.Failed() {
			s.logOperationProgress(t, id)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		var operation server.Operation
		decode(t, s.api.call(t, http.MethodGet, "/api/v1/operations/"+work.ID(id).String(), s.owner.session, nil, nil),
			http.StatusOK, "read operation phase", &operation)
		if status := operation.Status; status != nil {
			if status.Phase == phase {
				return operation
			}
			switch status.Phase {
			case server.OperationPhaseSucceeded, server.OperationPhaseFailed, server.OperationPhaseHeld,
				server.OperationPhasePartiallyApplied, server.OperationPhaseCancelled:
				t.Fatalf("operation %s ended in %s, want %s: %s", id, status.Phase, phase, redacted(marshalDeploy(t, status)))
			}
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatalf("operation %s did not reach %s: %s", id, phase, redacted(marshalDeploy(t, operation.Status)))
		}
	}
}

func (s *fullStack) logOperationProgress(t *testing.T, id server.UID) {
	t.Helper()
	var jobs, steps, receipts string
	err := s.admin.QueryRow(t.Context(), `SELECT
 (SELECT coalesce(jsonb_agg(jsonb_build_object('state',state,'attempt',attempt,'errors',errors))::text,'[]')
  FROM codename_queue.river_job WHERE args->>'operation_id'=$1),
 (SELECT coalesce(jsonb_agg(jsonb_build_object('step',s.step_no,'attempt',s.attempt,'completed',s.completed_at,
    'leaseUntil',s.lease_expires_at,'action',i.authorized_action,'issued',i.issued_at,'expires',i.expires_at,
    'signed',e.signed_at) ORDER BY s.step_no,i.sequence_no)::text,'[]')
  FROM codename.operation_steps s
  LEFT JOIN codename.step_signing_intents i USING (org_id,operation_id,step_no)
  LEFT JOIN codename.signed_envelopes e USING (org_id,operation_id,step_no,sequence_no)
  WHERE s.org_id=$2 AND s.operation_id=$1::text::uuid),
 (SELECT coalesce(jsonb_agg(jsonb_build_object('step',w.step_no,'action',i.authorized_action,'phase',w.phase,
    'result',w.result_code,'at',w.committed_at,'attempt',w.attempt)
    ORDER BY w.step_no,w.sequence_no,w.report_counter)::text,'[]')
  FROM codename.work_receipts w JOIN codename.step_signing_intents i USING (org_id,operation_id,step_no,sequence_no)
  WHERE w.org_id=$2 AND w.operation_id=$1::text::uuid)`, id.String(), s.org).Scan(&jobs, &steps, &receipts)
	if err != nil {
		t.Logf("operation progress unavailable: %s", redacted(err.Error()))
		return
	}
	t.Logf("operation progress %s: jobs=%s steps=%s receipts=%s", id, redacted(jobs), redacted(steps), redacted(receipts))
}
