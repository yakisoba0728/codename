//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/signing"
	"github.com/codename-dev/codename/internal/agent/executor"
	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
	"github.com/getkin/kin-openapi/openapi3"
)

// Only the external runtime result is injected. The API, worker, signer,
// node journal, signed receipt inbox and the next dispatch all run normally.
func TestRolloutCandidateRecovery(t *testing.T) {
	for _, kind := range []work.RuntimeKind{work.RuntimeDocker, work.RuntimeKubernetes} {
		name := "Docker"
		if kind == work.RuntimeKubernetes {
			name = "Kubernetes"
		}
		t.Run(name, func(t *testing.T) {
			ctx, admin, dsns := migratedFixture(t)
			root, err := filepath.Abs("../../..")
			require(t, err)
			testAPIProcessWith(t, ctx, admin, root, dsns, false, func(f *apiFixture, installation, other work.ID, key []byte) {
				h := newHierarchyFixture(t, f, admin, installation, other, dsns["api"], key)
				h.signerDSN, h.gatewayDSN = dsns["signer"], dsns["gateway"]
				h.projects(t)
				h.environments(t)
				h.applications(t)
				cluster, revision, base := h.seedLiveScale(t)
				var origin work.ID
				require(t, admin.QueryRow(ctx, `SELECT origin_operation_id::text FROM codename.revisions WHERE (org_id,id)=($1,$2)`,
					h.orgID(), revision).Scan((*stringID)(&origin)))
				finishFixtureRelease(t, ctx, admin, h.orgID(), origin, model.OperationSucceeded)
				_, err := admin.Exec(ctx, "UPDATE codename.installations SET issuance_locked=false WHERE id=$1", installation)
				require(t, err)
				lab := recoveryRollout{scaleWorker: h.startScaleWorker(t, revision), kind: kind, placementID: h.placement,
					base: base, discard: 3, ordinal: "0"}
				if kind == work.RuntimeKubernetes {
					lab.placementID, lab.discard, lab.ordinal = cluster, 5, "n/a"
				}
				lab.exercise(t)
			})
		})
	}
}

type recoveryRollout struct {
	*scaleWorker
	kind        work.RuntimeKind
	placementID work.ID
	base        int64
	discard     uint32
	ordinal     string
}

func (lab *recoveryRollout) exercise(t *testing.T) {
	t.Helper()
	failed := runtime.Receipt{Outcome: runtime.OutcomeObserved, Code: string(errcode.RUN002)}
	rejected := runtime.Receipt{Outcome: runtime.OutcomeRejected, Code: string(errcode.RUN002)}
	const reclaim = work.DockerReclaimStepBase
	// A failed Prepare left a candidate. Two rejections end its own cleanup.
	first := lab.deploy(t, lab.revision)
	lab.report(t, first, 0, 1, lab.revision, failed)
	lab.rejectDiscard(t, first, rejected)
	lab.waitPhase(t, first, "Failed")
	lab.checkRetained(t, lab.revision, first)

	// The next rollout reclaims the candidate before preparing a new one.
	next := lab.newRevision(t)
	second := lab.deploy(t, next)
	start := lab.awaitWork(t, second, reclaim, 1, lab.revision)
	pending := lab.checkHistory(t, second, lab.revision, first, 1, "Pending")
	declined := lab.executeResult(t, start, rejected)
	lab.checkRetained(t, lab.revision, first)
	end := lab.awaitWork(t, second, reclaim, 2, lab.revision)
	completed := lab.executeResult(t, end, runtime.Receipt{Outcome: runtime.OutcomeObserved})
	checkReissued(t, start, end)
	prepare := lab.awaitWork(t, second, 0, 1, next)
	lab.checkRetained(t, work.ID{}, work.ID{})
	lab.executeResult(t, prepare, failed)
	lab.report(t, second, lab.discard, 1, next, failed)
	lab.waitPhase(t, second, "Failed")
	lab.checkRetained(t, next, second)
	history := lab.checkHistory(t, second, lab.revision, first, 2, "Succeeded")
	if history == pending {
		t.Fatal("settling a reclaim did not change the operation version")
	}
	lab.checkClients(t, second, history)

	// A completed retirement carrying a failure code must not be reissued.
	another := lab.newRevision(t)
	third := lab.deploy(t, another)
	lab.report(t, third, reclaim, 1, next, failed)
	lab.report(t, third, 0, 1, another, rejected)
	lab.waitPhase(t, third, "Failed")
	lab.checkHistory(t, third, next, second, 1, "Failed")
	lab.checkRetained(t, next, second)

	// A second rejection settles the reclaim and leaves the candidate for
	// later. This operation continues to its own Prepare.
	fourth := lab.deploy(t, another)
	lab.rejectTwice(t, fourth, reclaim, next, rejected)
	lab.report(t, fourth, 0, 1, another, rejected)
	lab.waitPhase(t, fourth, "Failed")
	lab.checkHistory(t, fourth, next, second, 2, "Rejected")
	lab.checkRetained(t, next, second)

	last := lab.deploy(t, another)
	lab.report(t, last, reclaim, 1, next, runtime.Receipt{Outcome: runtime.OutcomeUnknown})
	lab.waitPhase(t, last, "Held")
	lab.checkHistory(t, last, next, second, 1, "Unknown")
	lab.checkRetained(t, next, second)
	lab.replayHistory(t, second, declined, completed)
	if again := lab.checkHistory(t, second, lab.revision, first, 2, "Succeeded"); again != history {
		t.Fatalf("later rollouts changed the previous operation version: %q -> %q", history, again)
	}
	var attempts, reclaims, other int
	require(t, lab.admin.QueryRow(lab.ctx, `SELECT count(*), count(*) FILTER (WHERE step_no=$3 AND attempt=1),
    count(*) FILTER (WHERE step_no<>$3) FROM codename.step_signing_intents WHERE (org_id,operation_id)=($1,$2)`,
		lab.orgID(), last, reclaim).Scan(&attempts, &reclaims, &other))
	if attempts != 1 || reclaims != 1 || other != 0 {
		t.Fatalf("unknown work advanced: intents=%d reclaims=%d other=%d", attempts, reclaims, other)
	}
}

func (lab *recoveryRollout) rejectDiscard(t *testing.T, operation work.ID, rejected runtime.Receipt) {
	t.Helper()
	first := lab.awaitWork(t, operation, lab.discard, 1, lab.revision)
	if lab.kind == work.RuntimeDocker {
		// The environment is ahead of the session. Renew the session at
		// the next generation between the two signatures.
		var session, approval uint64
		require(t, lab.admin.QueryRow(lab.ctx, `SELECT org.policy_generation,o.policy_generation
FROM codename.organizations org JOIN codename.operations o ON o.org_id=org.id
WHERE org.id=$1 AND o.id=$2`, lab.orgID(), operation).Scan(&session, &approval))
		if session >= approval || first.PolicyGeneration != session {
			t.Fatalf("discard policy=%d, session=%d, approval=%d", first.PolicyGeneration, session, approval)
		}
		_, err := lab.admin.Exec(lab.ctx, "UPDATE codename.organizations SET policy_generation=policy_generation+1 WHERE id=$1", lab.orgID())
		require(t, err)
	}
	lab.executeResult(t, first, rejected)
	second := lab.report(t, operation, lab.discard, 2, lab.revision, rejected)
	checkReissued(t, first, second)
	if lab.kind == work.RuntimeDocker && second.PolicyGeneration != first.PolicyGeneration+1 {
		t.Fatalf("reissued under old policy %d", second.PolicyGeneration)
	}
}

func (lab *recoveryRollout) newRevision(t *testing.T) work.ID {
	t.Helper()
	revision := newFixtureID(t)
	_, err := lab.admin.Exec(lab.ctx, `WITH revision AS (
    INSERT INTO codename.revisions (org_id,project_id,environment_id,application_id,id,spec_digest,immutable_spec,origin_operation_id,origin_plan_id)
    SELECT org_id,project_id,environment_id,application_id,$3,sha256(uuid_send($3)),immutable_spec,origin_operation_id,origin_plan_id
    FROM codename.revisions WHERE (org_id,id)=($1,$2) RETURNING *
)
INSERT INTO codename.revision_artifacts (org_id,project_id,environment_id,application_id,revision_id,artifact_id)
SELECT r.org_id,r.project_id,r.environment_id,r.application_id,r.id,a.artifact_id FROM revision r
JOIN codename.revision_artifacts a ON (a.org_id,a.revision_id)=(r.org_id,$2)`, lab.orgID(), lab.revision, revision)
	require(t, err)
	return revision
}

func (lab *recoveryRollout) deploy(t *testing.T, revision work.ID) work.ID {
	t.Helper()
	plan := lab.plan(t, lab.application+"/releases/plan", lab.token, map[string]any{
		"baseGeneration": lab.base, "revisionRef": revision.String(), "placementRefs": []string{lab.placementID.String()},
	}, 201)
	lab.base++
	return work.ID(lab.apply(t, plan, lab.token, "", nil, 202).Metadata.Uid)
}

func (lab *recoveryRollout) waitPhase(t *testing.T, operation work.ID, want string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		select {
		case err := <-lab.failed:
			t.Fatalf("signing failed: %v", err)
		case extra := <-lab.delivered:
			wire := new(workcodec.SignedEnvelope)
			require(t, workcodec.Decode(ports.WirePayload(extra).Bytes(), wire))
			t.Fatalf("unexpected work instead of %s: step=%d attempt=%d", want, wire.Step, wire.Attempt)
		case <-time.After(50 * time.Millisecond):
			phase := operationPhase(t, lab.ctx, lab.admin, ports.StepKey{OrganizationID: lab.orgID(), OperationID: ports.OperationID(operation)})
			if phase == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("operation phase = %s, want %s", phase, want)
			}
		}
	}
}

func (lab *recoveryRollout) checkRetained(t *testing.T, revision, creator work.ID) {
	t.Helper()
	var app server.Application
	lab.call(t, false, "GET", lab.application, lab.token, nil, 200, &app)
	want := ""
	if revision != (work.ID{}) {
		want = fmt.Sprintf("revision %s ordinal 0 operation %s", revision, creator)
	}
	var got string
	for _, condition := range app.Status.Conditions {
		if condition.Type == "RetainedInstances" {
			if condition.Status != "True" || condition.Message == nil {
				t.Fatalf("bad retention condition: %+v", condition)
			}
			got += *condition.Message
		}
	}
	if got != want {
		t.Fatalf("retained instances = %q, want %q", got, want)
	}
}

func (lab *recoveryRollout) checkHistory(t *testing.T, operation, revision, creator work.ID, attempt int, result string) string {
	t.Helper()
	var view server.Operation
	path := "/api/v1/operations/" + operation.String()
	lab.call(t, false, "GET", path, lab.token, nil, 200, &view)
	lab.call(t, false, "GET", path, lab.readOnly, nil, 404, nil)
	if view.Status == nil || len(view.Status.Conditions) != 1 || view.Status.Conditions[0].Message == nil {
		t.Fatalf("missing reclaim history for %s: %+v", operation, view.Status)
	}
	entry := view.Status.Conditions[0]
	want := fmt.Sprintf("step %d attempt %d revision %s ordinal %s operation %s result %s",
		work.DockerReclaimStepBase, attempt, revision, lab.ordinal, creator, result)
	if entry.Type != "CandidateReclaimed" || entry.Reason != "Reclaim"+result || *entry.Message != want || entry.LastTransitionTime.IsZero() {
		t.Fatalf("reclaim history = %+v %s, want %s", entry, *entry.Message, want)
	}
	return view.Metadata.ResourceVersion
}

func (lab *recoveryRollout) checkClients(t *testing.T, operation work.ID, version string) {
	t.Helper()
	show := func(output string) []byte {
		t.Helper()
		var stdout, stderr bytes.Buffer
		args := []string{"operation", "show", "--operation-id", operation.String(), "--lang", "ko", "-o", output}
		exit := cli.Run(lab.ctx, args, lab.cliOptions(lab.token, strings.NewReader(""), &stdout, &stderr))
		if exit != 0 {
			t.Fatalf("operation show %s: exit %d, %s", output, exit, stderr.String())
		}
		return stdout.Bytes()
	}
	var view server.Operation
	require(t, json.Unmarshal(show("json"), &view))
	if view.Metadata.ResourceVersion != version || view.Status == nil || len(view.Status.Conditions) != 1 || view.Status.Conditions[0].Message == nil {
		t.Fatalf("CLI lost the REST operation history: %+v", view.Status)
	}
	message := *view.Status.Conditions[0].Message
	if table := string(show("table")); !strings.Contains(table, "잔여 후보 회수") || !strings.Contains(table, message) {
		t.Fatalf("table lost the reclaim: %s", table)
	}
	if yaml := string(show("yaml")); !strings.Contains(yaml, "CandidateReclaimed") || !strings.Contains(yaml, message) {
		t.Fatalf("YAML lost the reclaim: %s", yaml)
	}
	// This rollout reclaimed successfully, then failed in its own Prepare.
	// The failed-operation exit code and the final operation must both survive.
	var stdout, stderr bytes.Buffer
	args := []string{"operation", "wait", "--operation-id", operation.String(), "--timeout", "15s", "-o", "json"}
	exit := cli.Run(lab.ctx, args, lab.cliOptions(lab.token, strings.NewReader(""), &stdout, &stderr))
	if exit != 8 || !strings.Contains(stdout.String(), message) {
		t.Fatalf("operation wait lost the reclaim: exit %d, %s %s", exit, stdout.String(), stderr.String())
	}
	lab.checkMCP(t, operation, version, message)
}

func (lab *recoveryRollout) checkMCP(t *testing.T, operation work.ID, version, message string) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../api/openapi/openapi.yaml")
	require(t, err)
	spec, err := json.Marshal(doc)
	require(t, err)
	s := &surfaces{hierarchyFixture: lab.hierarchyFixture, spec: spec}
	session := s.mcp(t, s.newReader(t, []string{"read"}), []string{"read"})
	reply := session.rpc("tools/call", map[string]any{"name": "operation_show", "arguments": map[string]any{"operationId": operation.String()}})
	if reply.Error != nil || reply.Result.IsError {
		t.Fatalf("operation_show failed: %+v %s", reply.Error, reply.Result.StructuredContent)
	}
	var tool server.Operation
	require(t, json.Unmarshal(reply.Result.StructuredContent, &tool))
	if tool.Metadata.ResourceVersion != version || tool.Status == nil || len(tool.Status.Conditions) != 1 ||
		tool.Status.Conditions[0].Message == nil || *tool.Status.Conditions[0].Message != message {
		t.Fatalf("operation_show lost the reclaim: %s", reply.Result.StructuredContent)
	}
}

// Replay both terminal reports after a later rollout has entered Held. Neither
// the old rejection nor the completion may reopen a step or alter a new run.
func (lab *recoveryRollout) replayHistory(t *testing.T, operation work.ID, rejected, completed []byte) {
	t.Helper()
	for _, frame := range [][]byte{rejected, completed} {
		require(t, lab.gateway.InsertReceipt(lab.ctx, lab.orgID(), frame))
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var processed int
		var valid bool
		require(t, lab.admin.QueryRow(lab.ctx, `
SELECT (SELECT count(processed_at) FROM codename.receipt_inbox WHERE org_id=$1 AND frame IN ($4,$5)),
       count(*) FILTER (WHERE phase='Rejected' AND sequence_no=1)=1 AND
       count(*) FILTER (WHERE phase='Completed' AND sequence_no=2)=1 AND max(sequence_no)=2
FROM codename.work_receipts WHERE (org_id,operation_id,step_no)=($1,$2,$3)`,
			lab.orgID(), operation, work.DockerReclaimStepBase, rejected, completed).Scan(&processed, &valid))
		if !valid || time.Now().After(deadline) {
			t.Fatalf("replayed reclaims: processed=%d, valid history=%t", processed, valid)
		}
		if processed == 4 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (lab *recoveryRollout) rejectTwice(t *testing.T, operation work.ID, step uint32, revision work.ID, rejected runtime.Receipt) {
	t.Helper()
	first := lab.report(t, operation, step, 1, revision, rejected)
	second := lab.report(t, operation, step, 2, revision, rejected)
	checkReissued(t, first, second)
}

func checkReissued(t *testing.T, first, second *workcodec.SignedEnvelope) {
	t.Helper()
	if !bytes.Equal(first.WorkDigest, second.WorkDigest) || first.AgentId != second.AgentId || first.TargetId != second.TargetId ||
		first.LeaseFence >= second.LeaseFence || first.ResourceFence > second.ResourceFence {
		t.Fatal("reissued work changed its identity or lost its fence")
	}
}

func (lab *recoveryRollout) report(t *testing.T, operation work.ID, step, attempt uint32, revision work.ID,
	result runtime.Receipt) *workcodec.SignedEnvelope {
	t.Helper()
	wire := lab.awaitWork(t, operation, step, attempt, revision)
	lab.executeResult(t, wire, result)
	return wire
}

func (lab *recoveryRollout) awaitWork(t *testing.T, operation work.ID, step, attempt uint32, revision work.ID) *workcodec.SignedEnvelope {
	t.Helper()
	wire := new(workcodec.SignedEnvelope)
	select {
	case err := <-lab.failed:
		t.Fatalf("signing step %d attempt %d: %v", step, attempt, err)
	case signed := <-lab.delivered:
		require(t, workcodec.Decode(ports.WirePayload(signed).Bytes(), wire))
	case <-time.After(15 * time.Second):
		var state string
		require(t, lab.admin.QueryRow(lab.ctx, `SELECT jsonb_build_object(
    'phase',o.phase,'jobs',(SELECT jsonb_agg(jsonb_build_array(j.args->>'step_no',j.state,j.attempt)) FROM codename_queue.river_job j WHERE j.args->>'operation_id'=o.id::text),
    'reports',(SELECT jsonb_agg(jsonb_build_array(r.step_no,r.attempt,r.phase)) FROM codename.work_receipts r WHERE (r.org_id,r.operation_id)=(o.org_id,o.id)),
    'waiting',(SELECT count(*) FROM codename.receipt_inbox i WHERE i.org_id=o.org_id AND i.processed_at IS NULL),
    'denied',(SELECT count(*) FROM codename.audit_events a WHERE a.org_id=o.org_id AND a.action='agent.receipt' AND a.result='denied')
)::text FROM codename.operations o WHERE (o.org_id,o.id)=($1,$2)`, lab.orgID(), operation).Scan(&state))
		t.Fatalf("timeout for step=%d attempt=%d ledger=%s", step, attempt, state)
	}
	node := lab.nodes[wire.AgentId]
	if node == nil || node.target.Kind != lab.kind || wire.OperationId != operation.String() || wire.Step != step || wire.Attempt != attempt {
		t.Fatalf("unexpected work: operation=%s step=%d attempt=%d, want %s %d %d", wire.OperationId, wire.Step, wire.Attempt, operation, step, attempt)
	}
	if step == 0 && wire.Input.GetEnsureRevision().GetRevisionId() != revision.String() ||
		step != 0 && wire.Input.GetRetireRevision().GetRevisionId() != revision.String() {
		t.Fatalf("step %d did not address revision %s", step, revision)
	}
	return wire
}

func (lab *recoveryRollout) executeResult(t *testing.T, wire *workcodec.SignedEnvelope, result runtime.Receipt) []byte {
	t.Helper()
	node := lab.nodes[wire.AgentId]
	verify := func(_ context.Context, keyID string, input, sig []byte) error {
		if keyID != scaleKeyID || !signing.Verify(lab.key.PublicKey(), input, sig) {
			return workcodec.ErrWorkDenied
		}
		return nil
	}
	runner := executor.Executor{Journal: node.journal, Runtime: runtime.RuntimeExecutorStub{ApplyWork: func(_ context.Context, v runtime.VerifiedEnvelope) (runtime.Receipt, error) {
		result.Resource, result.ObservedAt = v.Action().Resource(), time.Now()
		return result, nil
	}}}
	if lab.kind == work.RuntimeKubernetes {
		runner.Bind = executor.KubernetesRevisionBinder{Target: node.target, Installation: lab.ref.InstallationID, Namespace: "scale-workload", Verify: verify}.Bind
	} else {
		runner.Bind = executor.DockerRevisionBinder{Target: node.target, Installation: lab.ref.InstallationID, Verify: verify}.Bind
	}
	identity := &workcodec.Hello{InstallationId: lab.ref.InstallationID.String(), OrgId: lab.orgID().String(),
		AgentId: node.target.AgentID.String(), TargetId: node.target.TargetID.String(), TargetKind: wire.TargetKind,
		Roles: []workcodec.AgentRole{wire.Role}, TrustGeneration: 1, EnrollmentGeneration: 1}
	cp := &workcodec.HelloResult{ProtocolVersion: 1, PolicyGeneration: wire.PolicyGeneration}
	challenge := work.SessionChallenge(node.session)
	var last []byte
	require(t, runner.Run(lab.ctx, wire, identity, cp, node.keyID, func(context.Context) (time.Time, error) {
		return time.Now().Add(15 * time.Second), nil
	}, func(receipt *workcodec.Receipt) error {
		report := workcodec.Clone(receipt)
		report.ReportProof.SessionId, report.ReportProof.SessionChallenge = node.session.String(), challenge[:]
		data, err := workcodec.SigningInput(report)
		require(t, err)
		report.ReportProof.Signature = ed25519.Sign(node.key, data)
		frame, err := workcodec.Canonical(report)
		require(t, err)
		last = frame
		return lab.gateway.InsertReceipt(lab.ctx, lab.orgID(), frame)
	}))
	return last
}
