//go:build linux && deploy && integration

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/cp/bootstrap"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
)

func (r *r6Installation) checkApprovedPush(t *testing.T, api *bootstrap.API, app, first work.ID) {
	t.Helper()
	if r.gitTriggerOperation(t, app, 1, r6Commit, "") != first {
		t.Fatal("the initial deployment did not originate from the approved branch poll")
	}
	initial := r.runningGitDigest(t, app, first, r6Commit)
	path := r.publicWebhookPath(t, api, "main")
	push := fmt.Sprintf(`{"ref":"refs/heads/main","after":%q,"repository":{"id":%d},"installation":{"id":%d}}`,
		r6NextCommit, r6Repository, r6Install)
	// Start just after a real scheduled poll so the push, rather than the
	// following minute's poll, is the first lookup of the changed branch.
	r.waitGitPoll(t)
	dir := filepath.Join(r.peers.dir, "github")
	require(t, os.WriteFile(filepath.Join(dir, "next-head"), nil, 0o644))
	delivery, replay := newUUID(t), newUUID(t)
	r.requireWebhookReceipt(t, api, path, delivery, "push", push, false)
	r.requireWebhookReceipt(t, api, path, delivery, "push", push, true)
	r.expectWebhookProcessed(t, delivery, true)
	r.requireWebhookReceipt(t, api, path, replay, "push", push, false)
	r.expectWebhookProcessed(t, replay, false)
	second := r.gitTriggerOperation(t, app, 2, r6NextCommit, delivery)
	r.waitProductOperation(t, server.UID(second), server.OperationPhaseSucceeded)
	current := r.runningGitDigest(t, app, second, r6NextCommit)
	if first == second || initial == current {
		t.Fatal("changing the approved build input did not change the release and the running image")
	}
	require(t, os.WriteFile(filepath.Join(dir, "expect-conditional"), nil, 0o644))
	r.waitGitPoll(t)
	var observations, operations int
	var etag string
	require(t, r.admin.QueryRow(t.Context(), `SELECT
 (SELECT count(*) FROM codename.trigger_observations WHERE org_id=$1 AND source_id=$2),
 (SELECT count(*) FROM codename.operations WHERE org_id=$1 AND authority='github-trigger' AND action='planAppDeploy'),
 accepted_etag FROM codename.trigger_observation_heads
WHERE org_id=$1 AND source_id=$2 AND source_ref='refs/heads/main' AND head_sha=$3 AND transition_no=2`,
		r.org, r.source, r6NextCommit).Scan(&observations, &operations, &etag))
	if observations != 2 || operations != 2 || etag != r6NextETag || r.runningGitDigest(t, app, second, r6NextCommit) != current {
		t.Fatalf("after push replay and conditional poll: observations=%d operations=%d etag=%q", observations, operations, etag)
	}
	t.Log("승인 브랜치 폴링과 push 각각 배포 1건, 동일 delivery·본문 재전송과 후속 304 폴링 후 실행 digest 유지")
}

func (r *r6Installation) gitTriggerOperation(t *testing.T, app work.ID, transition int, commit, delivery string) work.ID {
	t.Helper()
	var operation string
	require(t, r.admin.QueryRow(t.Context(), `SELECT o.id::text FROM codename.trigger_observations h
JOIN codename.source_connections s ON (s.org_id,s.id)=(h.org_id,h.source_id)
JOIN codename.operations o ON (o.org_id,o.trigger_ref,o.authority_ref)=(h.org_id,h.id,h.id)
JOIN codename.change_plans p ON (p.org_id,p.id,p.plan_digest)=(o.org_id,o.plan_id,o.plan_digest)
WHERE h.org_id=$1 AND h.source_id=$2 AND h.source_ref='refs/heads/main' AND h.transition_no=$3 AND h.observed_sha=$4
 AND h.delivery_id IS NOT DISTINCT FROM NULLIF($5,'')::uuid AND s.repository_id=$6 AND s.github_installation_id=$7
 AND o.authority='github-trigger' AND o.action='planAppDeploy' AND o.subject_id=$8 AND p.actor_kind='trigger'
 AND p.typed_input->'head'->>'Commit'=$4 AND p.typed_input->>'application'=$8::uuid::text`,
		r.org, r.source, transition, commit, delivery, fmt.Sprint(r6Repository), fmt.Sprint(r6Install), app).Scan(&operation))
	return parseID(t, operation)
}

func (r *r6Installation) runningGitDigest(t *testing.T, app, operation work.ID, commit string) string {
	t.Helper()
	image := r.builderImageEvidenceForCommit(t, app, operation, commit)
	_, digest, ok := strings.Cut(image, "@")
	if !ok {
		t.Fatal("the approved builder result has no digest")
	}
	tenant := deployTenant{stack: r.fullStack, application: app.String(), node: r.workload,
		registryEndpoint: r.peers.registryOrigin(), repository: r6RegistryRepo}
	tenant.assertRunningDigest(t, digest)
	return digest
}

func (r *r6Installation) waitGitPoll(t *testing.T) {
	t.Helper()
	var job, fence int64
	require(t, r.admin.QueryRow(t.Context(), `SELECT
 (SELECT coalesce(max(id),0) FROM codename_queue.river_job WHERE kind='github.poll'), lookup_fence_no
FROM codename.trigger_observation_heads WHERE org_id=$1 AND source_id=$2 AND source_ref='refs/heads/main'`,
		r.org, r.source).Scan(&job, &fence))
	r.wait("a fresh scheduled GitHub poll and completed source lookup", "worker", func() bool {
		var done bool
		require(t, r.admin.QueryRow(t.Context(), `SELECT EXISTS (
 SELECT FROM codename_queue.river_job WHERE kind='github.poll' AND queue='supply-periodic'
 AND id>$1 AND state='completed' AND attempt=1) AND EXISTS (
 SELECT FROM codename.trigger_observation_heads WHERE org_id=$2 AND source_id=$3 AND source_ref='refs/heads/main'
 AND lookup_fence_no>$4 AND lookup_expires_at IS NULL AND NOT lookup_pending)`, job, r.org, r.source, fence).Scan(&done))
		return done
	})
}
