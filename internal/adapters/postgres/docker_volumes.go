package postgres

import (
	"context"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// DockerStepVolume is one claim mounted into a Docker workload and the target of the server the claim lives on.
type DockerStepVolume struct {
	Claim, PinnedTarget ports.ID
	MountPath           string
	ReadOnly            bool
}

// DockerVolumes is every claim a service mounts and the availability that decides whether it may run with them.
type DockerVolumes struct {
	Mounts       []DockerStepVolume
	Availability string
}

// The allocator, worker and signer all compare the immutable revision to
// the current claim inventory. A later spec edit must never redirect a
// reviewed revision to another claim, including when rolling back.
const dockerRevisionVolumes = `
    coalesce(revision.immutable_spec->'services'->service.name::text->'volumes', '[]'::jsonb)
        = coalesce(service.spec->'volumes', '[]'::jsonb)
    AND (
        SELECT count(*) = jsonb_array_length(coalesce(service.spec->'volumes', '[]'::jsonb))
           AND count(*) <= 16
           AND coalesce(bool_and(
               placement.desired_replicas=1 AND placement.server_pin IS NOT NULL
               AND placement.server_pin=claim.server_id AND claim.access_mode='ReadWriteOnce'
               AND service.availability IN ('singleton','stateful') AND NOT m.read_only
               AND service.spec->'volumes' @> jsonb_build_array(
                   jsonb_build_object('claimRef',m.claim_id,'mountPath',m.mount_path))
               AND NOT EXISTS (SELECT FROM service_volume_mounts other
                   WHERE (other.org_id,other.claim_id)=(m.org_id,m.claim_id)
                     AND (other.service_id,other.mount_path)<>(m.service_id,m.mount_path))
           ),true)
        FROM service_volume_mounts m
        JOIN volume_claims claim ON (claim.org_id,claim.project_id,claim.environment_id,claim.id)
            =(m.org_id,m.project_id,m.environment_id,m.claim_id)
        WHERE (m.org_id,m.service_id)=(service.org_id,service.id)
    )`

// Only a reviewed interruption of a pinned, unrouted single writer may
// replace its container in place. dockerRevisionVolumes binds the claim.
const dockerWriterRestart = `
    service.availability IN ('singleton','stateful') AND placement.desired_replicas=1
    AND placement.server_pin IS NOT NULL AND stage.slot=1 AND routed.count=0
    AND EXISTS (SELECT FROM service_volume_mounts m WHERE (m.org_id,m.service_id)=(service.org_id,service.id))`

// dockerVolumeRows reads the mounts of a service through the columns both the worker and the signer may select.
const dockerVolumeRows = `
SELECT mount.claim_id, mount.mount_path, mount.read_only, claim.environment_id, pinned.id, service.availability,
       EXISTS (SELECT 1 FROM agents AS agent
               JOIN agent_progress_checkpoints AS session ON (session.org_id, session.agent_id, session.enrollment_generation, session.trust_generation)
                 = (agent.org_id, agent.id, agent.enrollment_generation, agent.trust_generation)
               WHERE agent.org_id = mount.org_id AND agent.target_id = $3 AND agent.approved_at IS NOT NULL AND agent.revoked_at IS NULL
                 AND agent.approved_roles = ARRAY['workload']::agent_role[]
                 AND session.active_session_id IS NOT NULL AND session.docker_volume_capable)
FROM service_volume_mounts AS mount
JOIN services AS service ON (service.org_id, service.id) = (mount.org_id, mount.service_id)
JOIN volume_claims AS claim ON (claim.org_id, claim.project_id, claim.environment_id, claim.id)
  = (mount.org_id, mount.project_id, mount.environment_id, mount.claim_id)
LEFT JOIN targets AS pinned ON (pinned.org_id, pinned.server_id, pinned.runtime) = (claim.org_id, claim.server_id, 'docker')
WHERE mount.org_id = $1 AND mount.service_id = $2
ORDER BY mount.mount_path, pinned.id`

// readDockerVolumes fails closed with WORK001 when a claim lives on another server than the target runs on,
// belongs to another environment, or the target's current agent session has not advertised docker-volume-revisions
// in its verified hello (the flag ConfirmWorkloadCapabilities records per session).
func readDockerVolumes(ctx context.Context, tx pgx.Tx, org, environment, service, target ports.ID) (DockerVolumes, error) {
	rows, err := tx.Query(ctx, dockerVolumeRows, postgresID(org), postgresID(service), postgresID(target))
	if err != nil {
		return DockerVolumes{}, databaseError("could not load service volume mounts", err)
	}
	defer rows.Close()
	var volumes DockerVolumes
	for rows.Next() {
		var claim, claimEnvironment, pinned pgtype.UUID
		var path string
		var readOnly, capable bool
		if err := rows.Scan(&claim, &path, &readOnly, &claimEnvironment, &pinned, &volumes.Availability, &capable); err != nil {
			return DockerVolumes{}, databaseError("could not read service volume mount", err)
		}
		if !capable || claimEnvironment.Bytes != environment || !pinned.Valid || pinned.Bytes != target {
			return DockerVolumes{}, errcode.WORK001
		}
		volumes.Mounts = append(volumes.Mounts, DockerStepVolume{Claim: claim.Bytes, PinnedTarget: pinned.Bytes, MountPath: path, ReadOnly: readOnly})
	}
	return volumes, databaseError("could not read service volume mounts", rows.Err())
}
