package postgres

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type VerifyPreviewBackend func(RouteBackendReview, work.RouteBackendBinding, netip.Addr, time.Time) (netip.AddrPort, error)

// One preview has exactly one healthy Docker slot. Its edge must belong to the
// preselected placement group. Neither the API nor a browser provides a host,
// port, workload agent, revision or IP address to the signer.
const previewBackend = `
SELECT agent.id,placement.service_id,slot.slot,slot.server_id,slot.target_id,placement.id,revision.id,original.id,
       host(host_node.private_address),count(*) OVER (),image.repository,artifact.digest::bytea,backend.number,` + revisionReadiness + `
FROM preview_instances pr
JOIN preview_groups g ON (g.org_id,g.id)=(pr.org_id,pr.group_id)
JOIN placement_groups pool ON (pool.org_id,pool.id)=(pr.org_id,g.placement_group_id)
JOIN targets edge ON (edge.org_id,edge.id,edge.server_id)=(pr.org_id,$6,pool.edge_server_id)
JOIN placements placement ON (placement.org_id,placement.application_id,placement.group_id)=(pr.org_id,pr.application_id,pool.id)
JOIN assignments slot ON (slot.org_id,slot.placement_id,slot.active_group_id)=(pr.org_id,placement.id,placement.group_id)
JOIN servers host_node ON (host_node.org_id,host_node.id)=(slot.org_id,slot.server_id)
JOIN targets t ON (t.org_id,t.id,t.server_id)=(pr.org_id,slot.target_id,slot.server_id)
JOIN agents agent ON (agent.org_id,agent.target_id)=(t.org_id,t.id)
JOIN agent_progress_checkpoints cp ON (cp.org_id,cp.agent_id,cp.trust_generation,cp.enrollment_generation)
    =(agent.org_id,agent.id,agent.trust_generation,agent.enrollment_generation)
JOIN release_placement_states serving ON (serving.org_id,serving.placement_id)=(placement.org_id,placement.id)
JOIN operations original ON (original.org_id,original.subject_id,original.trigger_ref)=(pr.org_id,pr.application_id,pr.observation_id)
JOIN revisions revision ON (revision.org_id,revision.application_id,revision.id,revision.origin_operation_id,revision.source_sha)=
    (pr.org_id,pr.application_id,serving.active_revision_id,original.id,pr.head_sha)
JOIN verified_builder_evidence build ON (build.org_id,build.id,build.operation_id,build.source_id,build.verified_commit)=
    (pr.org_id,revision.verified_build_ref,original.id,pr.source_id,pr.head_sha)
JOIN applications application ON (application.org_id,application.id)=(pr.org_id,pr.application_id)
JOIN services service ON (service.org_id,service.id)=(placement.org_id,placement.service_id)
JOIN revision_artifacts ra ON (ra.org_id,ra.revision_id)=(revision.org_id,revision.id)
JOIN artifact_submissions artifact ON (artifact.org_id,artifact.id,artifact.digest)=(ra.org_id,ra.artifact_id,build.image_digest)
JOIN registry_accounts registry ON (registry.org_id,registry.id)=(artifact.org_id,artifact.registry_id)
` + revisionImageJoin + `
WHERE (pr.org_id,pr.project_id,pr.environment_id,pr.application_id,pr.group_id)=($1,$2,$3,$4,$5)
  AND pool.runtime='docker' AND edge.runtime='docker' AND t.runtime='docker' AND placement.desired_replicas=1
  AND host_node.private_address IS NOT NULL AND host_node.decommissioned_at IS NULL
  AND agent.approved_roles=ARRAY['workload']::agent_role[] AND agent.approved_at IS NOT NULL
  AND agent.revoked_at IS NULL AND agent.trust_generation=$7 AND cp.docker_serving_capable
  AND registry.id=application.registry_id AND registry.pull_version_id IS NULL
  AND image.service_spec->>'type'='web' AND image.service_spec->'ports'->0->>'protocol'='http'
  AND jsonb_array_length(image.service_spec->'ports')=1 AND routed.count=0
  AND original.action='planAppDeploy' AND original.authority='github-trigger' AND original.phase='Succeeded'
  AND original.trust_generation=$7 AND original.release_id IS NOT NULL
  AND serving.active_revision_id=serving.last_healthy_revision_id
  AND build.approved_ref='refs/pull/' || pr.number::text || '/head'
`

func (s *previewReview) route(ctx context.Context, c previewaccess.Candidate) (previewaccess.Route, error) {
	var agent, service, server, target, placement, revision, operation pgtype.UUID
	var placed PlacedRevision
	var digest, checks []byte
	var slot, port int32
	var host string
	var count int64
	scope := s.state.Scope
	err := s.tx.QueryRow(ctx, previewBackend, postgresID(scope.Organization), postgresID(c.Project), postgresID(c.Environment),
		postgresID(c.Application), postgresID(scope.Group), postgresID(s.edge.Target), s.state.Trust).
		Scan(&agent, &service, &slot, &server, &target, &placement, &revision, &operation, &host, &count, &placed.Repository, &digest, &port, &checks)
	if errors.Is(err, pgx.ErrNoRows) {
		return previewaccess.Route{}, errcode.RUN002
	}
	if err != nil {
		return previewaccess.Route{}, databaseError("could not read preview workload", err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || count != 1 || slot <= 0 || !validate.PrivateBackendIP(ip) {
		return previewaccess.Route{}, errcode.RUN002
	}
	placed.Readiness, err = revisionHTTPReadiness(checks)
	if err != nil || len(digest) != len(placed.ImageDigest) || port <= 0 || port > 65535 {
		return previewaccess.Route{}, errcode.RUN002
	}
	placed.ID, placed.ImageDigest, placed.Port = revision.Bytes, work.Digest(digest), unsignedStepNumber(port)
	bind := work.RouteBackendBinding{ID: server.Bytes, Revision: revision.Bytes, Placement: placement.Bytes, Target: target.Bytes}
	proof, err := reviewDockerBackend(ctx, s.tx, scope.Installation, scope.Organization, bind, RouteBackendReview{
		Agent: agent.Bytes, Placed: placed, Service: service.Bytes, Slot: unsignedStepNumber(slot),
		ReadWork: func(generation uint64) ([]RouteBackendWork, error) {
			return s.completedWork(ctx, operation.Bytes, bind.Target, service.Bytes, generation)
		},
	})
	if err != nil {
		return previewaccess.Route{}, err
	}
	address, err := s.verify(proof, bind, ip, s.now)
	if err != nil || address.Addr() != ip || address.Port() == 0 {
		return previewaccess.Route{}, errcode.RUN002
	}
	until := min(c.Expires, s.edge.ExpiresAt.UnixMicro(), proof.Node.ExpiresAt.UnixMicro(), proof.LeaseUntil.UnixMicro())
	if until <= s.state.Issued {
		return previewaccess.Route{}, errcode.RUN002
	}
	return previewaccess.Route{Candidate: c, Revision: bind.Revision, Backend: address, Until: until}, nil
}

func (s *previewReview) completedWork(ctx context.Context, operation, target, service work.ID, generation uint64) ([]RouteBackendWork, error) {
	rows, err := s.tx.Query(ctx, `
SELECT i.operation_id,i.step_no,i.work_digest::bytea,i.canonical_input
FROM step_signing_intents i
JOIN signed_envelopes signed USING (org_id,operation_id,step_no,sequence_no)
JOIN work_receipts receipt USING (org_id,operation_id,step_no,sequence_no)
JOIN resource_fences f ON (f.org_id,f.target_id,f.resource_id)=(i.org_id,i.target_id,i.resource_id)
WHERE (i.org_id,i.operation_id,i.target_id,i.resource_id,i.resource_generation)=($1,$2,$3,$4,$5)
  AND i.role='workload' AND i.authorized_action='EnsureRevision' AND i.resource_fence<=f.fence_token
  AND receipt.phase='Completed' AND receipt.result_code IS NULL
ORDER BY i.resource_fence DESC LIMIT 32`, postgresID(s.state.Scope.Organization), postgresID(operation),
		postgresID(target), postgresID(service), signedStepGeneration(generation))
	if err != nil {
		return nil, databaseError("could not read approved preview workload", err)
	}
	return collectBackendWork(rows)
}
