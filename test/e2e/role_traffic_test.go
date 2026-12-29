//go:build linux && deploy && integration

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/transport/egress/probe"
	"github.com/moby/moby/client"
)

const roleTrafficPeriod = 50 * time.Millisecond
const roleStableSamples = 20

func (r *roleEdge) servingBackends(ctx context.Context, route work.ID) ([]string, error) {
	management, err := netip.ParseAddrPort(r.management)
	if err != nil {
		return nil, err
	}
	revision, err := probe.LocalTraefikRevision(ctx, management, roleRouteHost)
	if err != nil {
		return nil, err
	}
	return probe.LocalTraefikBackends(ctx, management, roleRouteHost, "route-"+route.String(), revision)
}

type roleRequestSample struct {
	Scheduled         time.Time `json:",omitzero"`
	Started, Finished time.Time
	Status            int
	Variant, Instance string
	Error             string `json:",omitempty"`
}

func (r *roleEdge) sample(ctx context.Context) roleRequestSample {
	started := time.Now()
	variant, instance, status, err := r.request(ctx)
	s := roleRequestSample{Started: started, Finished: time.Now(), Status: status, Variant: variant, Instance: instance}
	if err != nil {
		s.Error = "connection"
		var transport interface{ Timeout() bool }
		if urlErr, ok := err.(*url.Error); ok {
			transport = urlErr
		}
		if transport != nil && transport.Timeout() {
			s.Error = "timeout"
		}
	}
	return s
}

func (r *roleEdge) collectTraffic(ctx context.Context, stop, ready chan struct{}, result chan<- []roleRequestSample) {
	var requests sync.WaitGroup
	var mu sync.Mutex
	var samples []roleRequestSample
	tick := time.NewTicker(roleTrafficPeriod)
	defer tick.Stop()
	for scheduled := 0; ; scheduled++ {
		select {
		case <-stop:
			requests.Wait()
			slices.SortFunc(samples, func(a, b roleRequestSample) int { return a.Started.Compare(b.Started) })
			result <- samples
			return
		case due := <-tick.C:
			requests.Go(func() {
				sample := r.sample(ctx)
				sample.Scheduled = due
				mu.Lock()
				samples = append(samples, sample)
				mu.Unlock()
			})
			if scheduled == roleStableSamples-1 {
				close(ready)
			}
		}
	}
}

func writeTrafficEvidence(t *testing.T, name string, value any) {
	t.Helper()
	if directory := os.Getenv("CN_E2E_ROLE_EVIDENCE_DIR"); directory != "" {
		file, err := os.Create(filepath.Join(directory, name))
		require(t, err)
		defer func() { require(t, file.Close()) }()
		require(t, json.NewEncoder(file).Encode(value))
	}
}

type roleWorkload struct {
	Container, Instance, Revision string
}

func (r *deployTenant) servingWorkload(t *testing.T, node *stackNode, digest string) roleWorkload {
	t.Helper()
	running := r.runningOn(t, node)
	if len(running) != 1 || running[0].Labels["codename.example/digest"] != strings.TrimPrefix(digest, "sha256:") {
		t.Fatalf("server %s must have one running workload at %s, found %d", node.server, digest, len(running))
	}
	engine, err := node.daemon.NewClient()
	require(t, err)
	defer func() { require(t, engine.Close()) }()
	live, err := engine.ContainerInspect(t.Context(), running[0].ID, client.ContainerInspectOptions{})
	require(t, err)
	return roleWorkload{running[0].ID, live.Container.Config.Hostname, running[0].Labels["codename.example/revision"]}
}

func (s *fullStack) nodeBackend(t *testing.T, node *stackNode, backends []string) string {
	t.Helper()
	address, _ := s.nodeRouteNetwork(t, node.daemon)
	for _, backend := range backends {
		endpoint, err := url.Parse(backend)
		require(t, err)
		if endpoint.Hostname() == address.String() {
			return backend
		}
	}
	t.Fatalf("server %s has no approved endpoint in the route", node.server)
	return ""
}

// Sample the same TLS listener and Host throughout. The fixture answers with
// its Docker hostname, so two configured backends alone cannot pass this check.
func (r *roleEdge) checkReplicas(t *testing.T, a, b roleWorkload, samples *[]roleRequestSample) {
	t.Helper()
	seen := make(map[string]bool)
	for range roleStableSamples {
		sample := r.sample(t.Context())
		*samples = append(*samples, sample)
		if sample.Status != http.StatusOK || sample.Error != "" || sample.Variant != "replicated" ||
			(sample.Instance != a.Instance && sample.Instance != b.Instance) {
			t.Fatal("unexpected response from the replicated route")
		}
		seen[sample.Instance] = true
		time.Sleep(roleTrafficPeriod)
	}
	if len(seen) != 2 {
		t.Fatal("the same HTTPS route did not serve both running replicas")
	}
}

func TestE2E05(t *testing.T) {
	r, edge, nodes, key := prepareRoutedApp(t, 2)
	s := r.stack
	digest := r.installRoleImage(t, "replicated", key)
	op := r.releaseImage(t, digest)
	s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
	route := r.checkRouteGeneration(t, op.Metadata.Uid)
	first, survivor := r.servingWorkload(t, nodes[0], digest), r.servingWorkload(t, nodes[1], digest)
	if first.Instance == "" || survivor.Instance == "" || first.Instance == survivor.Instance ||
		first.Revision == "" || first.Revision != survivor.Revision {
		t.Fatal("the two Docker nodes must serve distinct instances of the same revision")
	}
	before, err := edge.servingBackends(t.Context(), route)
	require(t, err)
	if len(before) != 2 {
		t.Fatal("the edge must initially serve both Docker nodes")
	}
	failed, healthy := s.nodeBackend(t, nodes[0], before), s.nodeBackend(t, nodes[1], before)
	if failed == healthy {
		t.Fatal("the two servers share a backend address")
	}
	var started, excluded, stable, resumed time.Time
	var baseline, samples, recovered []roleRequestSample
	defer func() {
		writeTrafficEvidence(t, "e2e-05-traffic.json", map[string]any{
			"url": "https://" + roleRouteHost + "/", "route": route, "replicas": []roleWorkload{first, survivor},
			"baseline": baseline, "injected": started, "excluded": excluded, "stable": stable, "requests": samples,
			"resumed": resumed, "recovered": recovered,
		})
	}()
	r.waitSlotServing(t, map[work.ID]bool{nodes[0].server: true, nodes[1].server: true}, 2)
	edge.checkReplicas(t, first, survivor, &baseline)
	started = time.Now()
	_, err = s.engine.ContainerPause(t.Context(), nodes[0].daemon.Name, client.ContainerPauseOptions{})
	require(t, err)
	paused := true
	t.Cleanup(func() {
		if paused {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := s.engine.ContainerUnpause(ctx, nodes[0].daemon.Name, client.ContainerUnpauseOptions{})
			require(t, err)
		}
	})
	streak := 0
	deadline := started.Add(30 * time.Second)
	for time.Now().Before(deadline) && (streak < roleStableSamples || excluded.IsZero()) {
		if excluded.IsZero() {
			if backends, err := edge.servingBackends(t.Context(), route); err == nil && len(backends) == 1 && backends[0] == healthy {
				excluded = time.Now()
			}
		}
		sample := edge.sample(t.Context())
		samples = append(samples, sample)
		if !excluded.IsZero() && sample.Status == http.StatusOK && sample.Error == "" && sample.Variant == "replicated" && sample.Instance == survivor.Instance {
			streak++
			if streak == 1 {
				stable = sample.Finished
			}
		} else {
			streak = 0
		}
		time.Sleep(roleTrafficPeriod)
	}
	if excluded.IsZero() || excluded.Sub(started) > 15*time.Second || streak < roleStableSamples || stable.Sub(started) > 30*time.Second {
		t.Fatalf("QR-07 health exclusion within 15s and stable serving within 30s not observed (excluded=%v stable=%v streak=%d)",
			excluded, stable, streak)
	}
	// The operator sees the excluded slot and the serving count, and Docker
	// does not refill the slot on the surviving node.
	r.waitSlotServing(t, map[work.ID]bool{nodes[0].server: false, nodes[1].server: true}, 1)
	if r.servingWorkload(t, nodes[1], digest) != survivor {
		t.Fatal("Docker replaced the surviving instance during the outage")
	}
	_, err = s.engine.ContainerUnpause(t.Context(), nodes[0].daemon.Name, client.ContainerUnpauseOptions{})
	require(t, err)
	paused = false
	resumed = time.Now()
	s.wait("the original two healthy nodes to serve again", "public-edge", func() bool {
		backends, err := edge.servingBackends(s.ctx, route)
		return err == nil && len(backends) == 2 && slices.Contains(backends, failed) && slices.Contains(backends, healthy)
	})
	r.waitSlotServing(t, map[work.ID]bool{nodes[0].server: true, nodes[1].server: true}, 2)
	if r.servingWorkload(t, nodes[0], digest) != first || r.servingWorkload(t, nodes[1], digest) != survivor {
		t.Fatal("recovery did not preserve both original Docker instances")
	}
	edge.checkReplicas(t, first, survivor, &recovered)
	t.Logf("QR-07 backend excluded in %s, stable in %s, original replicas restored on the same HTTPS route", excluded.Sub(started), stable.Sub(started))
	assertRoleCanaries(t, s)
}

// waitSlotServing waits until the assignment API shows the edge's signed view
// of each slot and the placement's serving count.
func (r *deployTenant) waitSlotServing(t *testing.T, want map[work.ID]bool, serving int) {
	t.Helper()
	message := fmt.Sprintf("edge serves %d of %d desired replicas", serving, len(want))
	deadline := time.Now().Add(30 * time.Second)
	var last []server.Assignment
	for time.Now().Before(deadline) {
		var page server.AssignmentPage
		decode(t, r.owner.get(t, "read the slot serving view", r.environment+"/assignments?pageSize=50"), http.StatusOK, "assignment list", &page)
		last = page.Items
		matched := make(map[work.ID]bool)
		for _, item := range page.Items {
			id := work.ID(item.Spec.ServerRef)
			ready, listed := want[id]
			if !listed || item.Spec.PlacementRef.String() != r.placement || item.Status == nil ||
				len(item.Status.Conditions) != 1 {
				continue
			}
			condition := item.Status.Conditions[0]
			reason, phase := "EdgeServing", server.CommonPhaseReconciled
			if !ready {
				reason, phase = "EdgeExcluded", server.CommonPhaseDegraded
			}
			if condition.Type == "Ready" && condition.Reason == reason && condition.Message != nil && *condition.Message == message &&
				(item.Status.Phase == phase || (ready && item.Status.Phase == server.CommonPhasePending)) {
				matched[id] = true
			}
		}
		if len(matched) == len(want) && len(page.Items) == len(want) {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("the assignment view never showed %d serving replicas of %d: %+v", serving, len(want), last)
}

type roleRollout struct {
	Variant, Digest, Instance, Container string
	Revision                             work.ID
	Requested, Settled                   time.Time
	Drained                              time.Time
}

func (r *deployTenant) approvedRevision(t *testing.T, op server.Operation, digest string) work.ID {
	t.Helper()
	s := r.stack
	var revision work.ID
	require(t, s.admin.QueryRow(s.ctx, `SELECT r.revision_id FROM codename.releases r
JOIN codename.revision_artifacts ra ON (ra.org_id,ra.revision_id)=(r.org_id,r.revision_id)
JOIN codename.artifact_submissions a ON (a.org_id,a.id)=(ra.org_id,ra.artifact_id)
WHERE r.org_id=$1 AND r.id=$2 AND a.digest=decode(substr($3,8),'hex')`, s.org, op.Metadata.Uid, digest).Scan(&revision))
	return revision
}

func (r *deployTenant) rolloutResult(t *testing.T, op server.Operation, variant, digest string, started time.Time) roleRollout {
	t.Helper()
	s := r.stack
	s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
	revision := r.approvedRevision(t, op, digest)
	live := r.servingWorkload(t, r.node, digest)
	if live.Revision != revision.String() || live.Instance == "" {
		t.Fatalf("the serving engine did not converge to revision %s at %s", revision, digest)
	}
	var readyEvidence bool
	require(t, s.admin.QueryRow(s.ctx, `SELECT EXISTS (SELECT FROM codename.rollout_workload_evidence
WHERE org_id=$1 AND operation_id=$2)`, s.org, op.Metadata.Uid).Scan(&readyEvidence))
	if !readyEvidence {
		t.Fatal("the product rollout reached success without workload readiness evidence")
	}
	return roleRollout{Variant: variant, Digest: digest, Revision: revision, Instance: live.Instance, Container: live.Container,
		Requested: started, Settled: time.Now()}
}

func (r *deployTenant) drainTime(t *testing.T, op server.Operation, previous work.ID) time.Time {
	t.Helper()
	var input []byte
	var committed time.Time
	require(t, r.stack.admin.QueryRow(t.Context(), `SELECT i.canonical_input,w.committed_at FROM codename.step_signing_intents i
JOIN codename.work_receipts w USING (org_id,operation_id,step_no,sequence_no)
WHERE i.org_id=$1 AND i.operation_id=$2 AND i.authorized_action='RetireRevision' AND w.phase='Completed' AND w.result_code IS NULL`,
		r.stack.org, op.Metadata.Uid).Scan(&input, &committed))
	decoded, err := agentwire.DecodeEnvelopeInput(input)
	require(t, err)
	retired := decoded.GetRetireRevision()
	if retired == nil || retired.RevisionId != previous.String() || retired.DrainTimeoutSeconds != 5 {
		t.Fatal("the retired revision or its signed drain time did not match the plan")
	}
	return committed
}

func TestE2E09(t *testing.T) {
	r, edge, _, key := prepareRoutedApp(t, 1, prepareRolloutReceiver)
	s := r.stack
	s.subscribeRollouts(t)
	initial := r.installRoleImage(t, "baseline", key)
	started := time.Now()
	rollouts := []roleRollout{r.rolloutResult(t, r.releaseImage(t, initial), "baseline", initial, started)}
	bad := r.installRoleImage(t, "unready", key)
	variants := make(map[string]string, 10)
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("rollout-%02d", i)
		variants[name] = r.installRoleImage(t, name, key)
	}

	requests := make(chan []roleRequestSample, 1)
	stop := make(chan struct{})
	seen := make(chan struct{})
	go edge.collectTraffic(t.Context(), stop, seen, requests)
	var samples []roleRequestSample
	var rollbackSeconds []float64
	defer func() {
		if samples == nil {
			close(stop)
			samples = <-requests
		}
		writeTrafficEvidence(t, "e2e-09-traffic.json", map[string]any{
			"requests": samples, "rollouts": rollouts, "rollbackSeconds": rollbackSeconds, "percentile": "nearest-rank",
		})
	}()
	<-seen
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("rollout-%02d", i)
		previous := rollouts[len(rollouts)-1]
		started := time.Now()
		op := r.releaseImage(t, variants[name])
		current := r.rolloutResult(t, op, name, variants[name], started)
		current.Drained = r.drainTime(t, op, previous.Revision)
		rollouts = append(rollouts, current)
	}
	previous, stable := rollouts[len(rollouts)-2], rollouts[len(rollouts)-1]
	failed := r.releaseWithRetry(t, bad)
	ended := s.waitProductOperation(t, failed.Metadata.Uid, server.OperationPhaseFailed)
	r.assertCandidateDiscarded(t, failed, bad, stable)
	assertUserHealthFailure(t, ended)
	var returned roleRollout
	var recovery server.UID
	for i := 0; i < 10; i++ {
		if i > 0 {
			started := time.Now()
			op := s.planApply(t, r.appPath()+"/releases/plan", map[string]any{
				"baseGeneration": r.appGeneration(t), "revisionRef": stable.Revision.String(),
			})
			current := r.rolloutResult(t, op, stable.Variant, stable.Digest, started)
			current.Drained = r.drainTime(t, op, returned.Revision)
			rollouts = append(rollouts, current)
		}
		started := time.Now()
		rollback := s.planApply(t, r.appPath()+"/releases/rollback/plan", map[string]any{
			"baseGeneration": r.appGeneration(t), "placementRef": r.placement, "revisionRef": previous.Revision.String(),
		})
		accepted := time.Now()
		if i == 0 {
			recovery = rollback.Metadata.Uid
		}
		returned = r.rolloutResult(t, rollback, previous.Variant, previous.Digest, started)
		returned.Drained = r.drainTime(t, rollback, stable.Revision)
		rollouts = append(rollouts, returned)
		rollbackSeconds = append(rollbackSeconds, stableRoleResponse(t, edge, returned, accepted))
	}
	close(stop)
	samples = <-requests
	assertRoleRolloutTraffic(t, samples, rollouts)
	s.checkRolloutNotifications(t, failed.Metadata.Uid, recovery)
	// For ten measurements the nearest-rank p95 is the largest observation.
	p95 := slices.Max(rollbackSeconds)
	if p95 > 60 {
		t.Fatalf("QR-05 rollback p95 %.3fs exceeded 60s", p95)
	}
	t.Logf("QR-04 20 RPS × 10회, 오류 0 · QR-05 롤백 p95 %.3f초 (표본 %d)", p95, len(rollbackSeconds))
	assertRoleCanaries(t, s)
}

// Exercise both a retransmission after the apply response was lost and
// an independent attempt to deploy the same image while it is being verified.
func (r *deployTenant) releaseWithRetry(t *testing.T, digest string) server.Operation {
	t.Helper()
	s := r.stack
	reply := s.plan(t, r.appPath()+"/releases/plan", map[string]any{
		"baseGeneration": r.appGeneration(t), "oci": map[string]string{"digest": digest},
	})
	var plan server.ChangePlan
	decode(t, reply, http.StatusCreated, "plan the unready candidate", &plan)
	path := "/api/v1/change-plans/" + plan.Metadata.Uid.String() + "/apply"
	headers := idempotent()
	headers["If-Match"] = reply.etag
	apply := func() server.Operation {
		var op server.Operation
		decode(t, s.api.call(t, http.MethodPost, path, s.owner.session, map[string]any{}, headers),
			http.StatusAccepted, "apply the unready candidate", &op)
		return op
	}
	op := apply()
	r.waitReleaseAccepted(t, op)
	if repeated := apply(); repeated.Metadata.Uid != op.Metadata.Uid {
		t.Fatal("retransmitting the same approval created a second operation")
	}
	refused(t, r.applyRelease(t, digest), http.StatusConflict, "E-RES-002")
	return op
}

// assertCandidateDiscarded checks that a failed rollout retired its own
// candidate before it ended, so only the serving instance still runs.
func (r *deployTenant) assertCandidateDiscarded(t *testing.T, failed server.Operation, digest string, serving roleRollout) {
	t.Helper()
	candidate := r.approvedRevision(t, failed, digest)
	live := r.servingWorkload(t, r.node, serving.Digest)
	if live.Container != serving.Container || live.Instance != serving.Instance || live.Revision != serving.Revision.String() || candidate == serving.Revision {
		t.Fatal("the failed rollout did not preserve the serving instance")
	}
	engine, err := r.node.daemon.NewClient()
	require(t, err)
	defer func() { require(t, engine.Close()) }()
	remaining, err := engine.ContainerList(t.Context(), client.ContainerListOptions{
		All: true, Filters: client.Filters{}.Add("label", "codename.example/revision="+candidate.String()),
	})
	require(t, err)
	if len(remaining.Items) != 0 {
		t.Fatalf("the failed revision left %d containers behind", len(remaining.Items))
	}
	// RetireRevision binds the application, service, revision and ordinal.
	// Get the placement and slot from EnsureRevision on that same agent.
	var inputs [][]byte
	var sameNode bool
	require(t, r.stack.admin.QueryRow(t.Context(), `SELECT array_agg(i.canonical_input ORDER BY i.step_no),
 bool_and((i.target_id,i.agent_id)=($3::uuid,$4::uuid)) FROM codename.step_signing_intents i
JOIN codename.signed_envelopes e USING (org_id,operation_id,step_no,sequence_no)
JOIN codename.work_receipts w USING (org_id,operation_id,step_no,sequence_no)
WHERE i.org_id=$1 AND i.operation_id=$2 AND w.phase='Completed' AND w.result_code IS NULL`,
		r.stack.org, failed.Metadata.Uid, r.node.target, r.node.agent).Scan(&inputs, &sameNode))
	if len(inputs) != 2 || !sameNode {
		t.Fatalf("expected two completed actions on the candidate node, got %d (same node %t)", len(inputs), sameNode)
	}
	prepare, err := agentwire.DecodeEnvelopeInput(inputs[0])
	require(t, err)
	created := prepare.GetEnsureRevision()
	if created == nil || created.ApplicationId != r.application || created.PlacementId != r.placement ||
		created.Slot != 1 || created.RevisionId != candidate.String() || "sha256:"+fmt.Sprintf("%x", created.GetImage().GetDigest()) != digest {
		t.Fatal("the prepared instance did not match the failed release")
	}
	discard, err := agentwire.DecodeEnvelopeInput(inputs[1])
	require(t, err)
	if retired := discard.GetRetireRevision(); retired == nil || retired.RevisionId != created.RevisionId ||
		retired.ApplicationId != created.ApplicationId || retired.ServiceId != created.ServiceId || retired.RestartOrdinal != created.RestartOrdinal {
		t.Fatal("the failed rollout did not retire its own candidate")
	}
}

// assertUserHealthFailure checks that a candidate whose node reported it
// unready within the readiness window ended as user_health with no problem
// body, and kept that class through its own retirement (E2E-06 ruling R-1·R-3).
func assertUserHealthFailure(t *testing.T, ended server.Operation) {
	t.Helper()
	status := ended.Status
	if status == nil || status.FailureClass == nil || *status.FailureClass != "user_health" || status.Problem != nil {
		t.Fatalf("the failed candidate's operation = %s, want failureClass user_health and no problem", redacted(marshalDeploy(t, status)))
	}
}

func stableRoleResponse(t *testing.T, edge *roleEdge, returned roleRollout, accepted time.Time) float64 {
	t.Helper()
	streak := 0
	deadline := accepted.Add(time.Minute)
	var first time.Time
	for time.Now().Before(deadline) && streak < roleStableSamples {
		sample := edge.sample(t.Context())
		if sample.Status == http.StatusOK && sample.Variant == returned.Variant && sample.Instance == returned.Instance {
			streak++
			if streak == 1 {
				first = sample.Finished
			}
		} else {
			streak = 0
		}
		time.Sleep(roleTrafficPeriod)
	}
	if streak != roleStableSamples {
		t.Fatal("QR-05 prior digest did not serve 20 consecutive successful responses inside 60s")
	}
	return first.Sub(accepted).Seconds()
}

func assertRoleRolloutTraffic(t *testing.T, samples []roleRequestSample, rollouts []roleRollout) {
	t.Helper()
	if len(samples) < roleStableSamples {
		t.Fatal("QR-04 has fewer than 20 raw requests")
	}
	rps := float64(len(samples)-1) / samples[len(samples)-1].Started.Sub(samples[0].Started).Seconds()
	if rps < 19.8 {
		t.Fatalf("QR-04 raw requests did not sustain 20 RPS (observed %.3f)", rps)
	}
	window := 0
	for _, sample := range samples {
		for window+1 < len(rollouts) && !sample.Started.Before(rollouts[window+1].Requested) {
			window++
		}
		current := rollouts[window]
		valid := sample.Variant == current.Variant && sample.Instance == current.Instance
		if window > 0 && !sample.Finished.After(current.Drained) {
			previous := rollouts[window-1]
			valid = valid || sample.Variant == previous.Variant && sample.Instance == previous.Instance
		}
		if sample.Status != http.StatusOK || sample.Error != "" || !valid {
			t.Fatalf("QR-04 unexpected public response: %+v", sample)
		}
	}
}
