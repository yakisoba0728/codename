//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

// A single-writer claim reaches signed Docker work only when the target runs on the server the claim lives on,
// can bind volumes, and the claim belongs to the work's environment. The worker and the signer each read this
// from their own columns and refuse otherwise.
func TestDockerVolumesBindToTheTargetServer(t *testing.T) {
	const digestHex = "7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b7b"
	ctx, admin, dsns := releasedOCIWithSpec(t, digestHex, `
UPDATE codename.services SET availability='stateful',
    spec=spec || '{"availability":"stateful","volumes":[{"claimRef":"00000000-0000-4000-8000-0000000003c1","mountPath":"/data"}]}'::jsonb
WHERE id='00000000-0000-4000-8000-0000000000e2';
UPDATE codename.placements SET server_pin='00000000-0000-4000-8000-0000000000a4'
WHERE id='00000000-0000-4000-8000-0000000000e4';
WITH declared AS (
    SELECT a.id, jsonb_set(jsonb_set(a.spec,'{services,service}',s.spec),
        '{placements,0,scheduling}',jsonb_build_object('serverRef',p.server_pin)) AS spec
    FROM codename.applications a
    JOIN codename.services s ON (a.org_id,a.id)=(s.org_id,s.application_id)
    JOIN codename.placements p ON (s.org_id,s.id)=(p.org_id,p.service_id)
    WHERE s.id='00000000-0000-4000-8000-0000000000e2'
)
UPDATE codename.applications a SET spec=d.spec,spec_digest=sha256(convert_to(d.spec::text,'UTF8'))
FROM declared d WHERE a.id=d.id;
INSERT INTO codename.servers (org_id,id,name,roles,network_provider)
VALUES ('00000000-0000-4000-8000-00000000000a','00000000-0000-4000-8000-0000000002a4','srv-other','{workload}','byo');
INSERT INTO codename.volume_claims (org_id,project_id,environment_id,id,name,server_id,size_bytes)
VALUES ('00000000-0000-4000-8000-00000000000a','00000000-0000-4000-8000-0000000000a2','00000000-0000-4000-8000-0000000000a3',
    '00000000-0000-4000-8000-0000000003c1','data','00000000-0000-4000-8000-0000000000a4',1073741824);
INSERT INTO codename.service_volume_mounts (org_id,project_id,environment_id,application_id,service_id,claim_id,mount_path,read_only)
VALUES ('00000000-0000-4000-8000-00000000000a','00000000-0000-4000-8000-0000000000a2','00000000-0000-4000-8000-0000000000a3',
    '00000000-0000-4000-8000-0000000000a8','00000000-0000-4000-8000-0000000000e2','00000000-0000-4000-8000-0000000003c1','/data',false);
`)
	installation := work.ID{6: 0x40, 8: 0x80, 15: 1}
	org := work.ID{6: 0x40, 8: 0x80, 15: 0x0a}
	target := work.ID{6: 0x40, 8: 0x80, 15: 0xa5}
	claim := work.ID{6: 0x40, 8: 0x80, 14: 0x03, 15: 0xc1}
	worker, err := postgres.OpenWorker(ctx, dsns["worker"], installation, 2, time.Minute)
	require(t, err)
	defer worker.Close()
	signer, err := postgres.Open(ctx, dsns["signer"], postgres.Signer, 1)
	require(t, err)
	defer signer.Close()
	// The capability reaches the database only through the verified hello's recording path, per session.
	agent := work.ID{6: 0x40, 8: 0x80, 15: 0xa6}
	scope := postgres.AgentScope{Installation: installation, Org: org, Agent: agent}
	hello := func(session work.ID, volumes bool) {
		t.Helper()
		require(t, signer.InAgentTx(ctx, scope, false, func(tx *postgres.AgentTx) error {
			if err := tx.SaveCheckpoint(ctx, postgres.AgentIdentityRow{Trust: 1, Enrollment: 1},
				postgres.AgentCheckpointRow{Instance: newFixtureID(t), Session: session}); err != nil {
				return err
			}
			return tx.ConfirmWorkloadCapabilities(ctx, session, true, true, false, volumes, false)
		}))
	}
	session := newFixtureID(t)
	key := ports.StepKey{OrganizationID: org, OperationID: ports.OperationID(work.ID{6: 0x40, 8: 0x80, 15: 0xf2}),
		Step: 0, TrustGeneration: 1, HolderID: newFixtureID(t)}

	if _, err := worker.DockerStepSource(ctx, key); err == nil {
		t.Fatal("worker resolved a volume mount before any session advertised the capability")
	}
	hello(session, false)
	if _, err := worker.DockerStepSource(ctx, key); err == nil {
		t.Fatal("worker resolved a volume mount for a session that did not advertise the capability")
	}
	hello(session, true)
	step, err := worker.DockerStepSource(ctx, key)
	require(t, err)
	if got := step.Volumes; got.Availability != "stateful" || len(got.Mounts) != 1 || got.Mounts[0] !=
		(postgres.DockerStepVolume{Claim: claim, PinnedTarget: target, MountPath: "/data"}) {
		t.Fatalf("worker read volumes %+v, want the claim pinned to target %s", got, target)
	}
	_, err = worker.PrepareDockerStep(ctx, key, func(step postgres.DockerStep) ([]byte, work.Digest, error) {
		input, raw, err := agentwire.PrepareDockerRevision(agentwire.DockerRevisionInput{
			Application: step.Application, Service: step.Service, Revision: step.Revision, Placement: step.Placement,
			Slot: step.Slot, Repository: step.Repository, ImageDigest: step.ImageDigest, Port: step.Port,
			Volumes:      []agentwire.DockerVolumeInput{{Claim: claim, PinnedTarget: step.Volumes.Mounts[0].PinnedTarget, MountPath: "/data"}},
			Availability: step.Volumes.Availability,
		})
		return raw, input.Digest, err
	})
	require(t, err)
	evidence := func() (postgres.ManagedStepEvidence, error) {
		var e postgres.ManagedStepEvidence
		err := signer.InSigningStep(ctx, installation, key, func(tx *postgres.SigningStepTx) error {
			var err error
			e, err = tx.Evidence(ctx)
			return err
		})
		return e, err
	}
	e, err := evidence()
	if err != nil {
		t.Fatalf("signer could not read the mounts of the approved service: %v", err)
	}
	if len(e.Volumes.Mounts) != 1 || e.Volumes.Mounts[0].Claim != claim || e.Volumes.Mounts[0].PinnedTarget != target {
		t.Fatalf("signer read volumes %+v, want the claim pinned to target %s", e.Volumes, target)
	}

	for _, deny := range []struct{ name, sql, restore string }{
		{"mount missing from the current service specification",
			`UPDATE codename.services SET spec=spec-'volumes' WHERE id='00000000-0000-4000-8000-0000000000e2'`,
			`UPDATE codename.services SET spec=spec || '{"volumes":[{"claimRef":"00000000-0000-4000-8000-0000000003c1","mountPath":"/data"}]}'::jsonb WHERE id='00000000-0000-4000-8000-0000000000e2'`},
		{"claim on another server",
			`UPDATE codename.volume_claims SET server_id='00000000-0000-4000-8000-0000000002a4' WHERE id='00000000-0000-4000-8000-0000000003c1'`,
			`UPDATE codename.volume_claims SET server_id='00000000-0000-4000-8000-0000000000a4' WHERE id='00000000-0000-4000-8000-0000000003c1'`},
		{"target without the volume capability",
			`UPDATE codename.agent_progress_checkpoints SET docker_volume_capable=false WHERE agent_id='00000000-0000-4000-8000-0000000000a6'`,
			`UPDATE codename.agent_progress_checkpoints SET docker_volume_capable=true WHERE agent_id='00000000-0000-4000-8000-0000000000a6'`},
		{"agent whose enrollment was revoked",
			`UPDATE codename.agents SET revoked_at=now() WHERE id='00000000-0000-4000-8000-0000000000a6'`,
			// Revocation is write-once, so only the fixture's replica role may undo it.
			`SET session_replication_role = replica;
UPDATE codename.agents SET revoked_at=NULL WHERE id='00000000-0000-4000-8000-0000000000a6';
SET session_replication_role = DEFAULT`},
		{"claim of another environment",
			`SET session_replication_role = replica;
UPDATE codename.volume_claims SET environment_id='00000000-0000-4000-8000-0000000003e1' WHERE id='00000000-0000-4000-8000-0000000003c1';
UPDATE codename.service_volume_mounts SET environment_id='00000000-0000-4000-8000-0000000003e1' WHERE claim_id='00000000-0000-4000-8000-0000000003c1';
SET session_replication_role = DEFAULT`,
			`SET session_replication_role = replica;
UPDATE codename.volume_claims SET environment_id='00000000-0000-4000-8000-0000000000a3' WHERE id='00000000-0000-4000-8000-0000000003c1';
UPDATE codename.service_volume_mounts SET environment_id='00000000-0000-4000-8000-0000000000a3' WHERE claim_id='00000000-0000-4000-8000-0000000003c1';
SET session_replication_role = DEFAULT`},
	} {
		execute(t, ctx, admin, deny.sql)
		if _, err := evidence(); !errors.Is(err, postgres.ErrNotFound) {
			t.Fatalf("signer resolved work with a %s: %v", deny.name, err)
		}
		if _, err := worker.DockerStepSource(ctx, key); err == nil {
			t.Fatalf("worker resolved a step with a %s", deny.name)
		}
		execute(t, ctx, admin, deny.restore)
		if _, err := evidence(); err != nil {
			t.Fatalf("signer did not recover after restoring the %s: %v", deny.name, err)
		}
	}
	// A new session starts without the capability until its own verified hello advertises it again.
	hello(newFixtureID(t), false)
	if _, err := evidence(); !errors.Is(err, postgres.ErrNotFound) {
		t.Fatalf("signer resolved work for a session that did not advertise the capability: %v", err)
	}
	if _, err := worker.DockerStepSource(ctx, key); err == nil {
		t.Fatal("worker resolved a step for a session that did not advertise the capability")
	}
}
