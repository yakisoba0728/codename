//go:build integration

package docker_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/testkit"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// A deployment with a single writer can fail Verify after Prepare has
// stopped its predecessor. The operator explicitly approves the rollback.
func TestR4ProductDockerExclusiveManualRecovery(t *testing.T) {
	testkit.WithLiveTimeout(t, 8*time.Minute)
	closed := &container.Config{Cmd: []string{"/bin/httpd", "-f", "-p", "8081", "-h", "/data"}}
	f, edge, nodes, first, _, extra := startR4DockerCluster(t, false, false, 1, closed)
	n := nodes[0]
	api, intake, key := f.startR4REST(first, extra[0])
	app := api.declareR4Service("r4-manual-recovery", fixtureRepo+":fixture", "stateful", 2)
	appID := work.ID(app.Metadata.Uid).String()
	path := r4RESTEnv + "/applications/" + appID
	f.seedR4EdgeRoute(appID, r4EdgeRoute, r4EdgeHost)
	var placement string
	f.query("SELECT id::text FROM placements WHERE application_id=$1", &placement, appID)
	// Seed an existing claim on the sole workload host. The worker and
	// signer must resolve the pin and the actual node must bind the volume.
	const claim = "00000000-0000-4000-8000-0000000003c1"
	f.sql(`INSERT INTO volume_claims (org_id,project_id,environment_id,id,name,server_id,size_bytes)
SELECT p.org_id,p.project_id,p.environment_id,$1,'data',t.server_id,1073741824
FROM placements p JOIN targets t ON t.org_id=p.org_id AND t.id=$2 WHERE p.id=$3`, claim, r2Target, placement)
	f.sql(`INSERT INTO service_volume_mounts (org_id,project_id,environment_id,application_id,service_id,claim_id,mount_path,read_only)
SELECT org_id,project_id,environment_id,application_id,service_id,$1,'/data',false FROM placements WHERE id=$2`, claim, placement)

	initial, stable := api.deploy(app, intake, key, first)
	deployID := work.ID(initial.Metadata.Uid).String()
	f.waitR4Rollout(deployID)
	f.assertR4Serving(n.engine, appID, placement, deployID, stable.String(), first)
	original := r4WorkloadContainers(t, n.engine)[0].ID
	writers := func() []container.Summary {
		return must(n.engine.ContainerList(f.ctx, client.ContainerListOptions{
			Filters: client.Filters{}.Add("volume", "cn-vol-"+claim),
		})).Items
	}
	updateVolume(t, n, original)
	api.call(http.MethodGet, path, nil, "", http.StatusOK, &app)
	failed, candidate := api.deploy(app, intake, key, extra[0])
	failedID := work.ID(failed.Metadata.Uid).String()
	f.wait("the new revision has exclusive access to the claim", func() bool {
		active := writers()
		if len(active) > 1 {
			t.Fatalf("more than one writer for the claim: %+v", active)
		}
		return len(active) == 1 && active[0].Labels["codename.example/revision"] == candidate.String()
	})
	f.waitR4Phase(failedID, "Failed", 4*time.Minute)
	old := r4WorkloadContainers(t, n.engine)
	if len(old) != 1 || old[0].ID != original || old[0].State != container.StateExited || len(writers()) != 0 || f.r4UnreadyReports(failedID) == 0 {
		t.Fatalf("expected the original writer to stay stopped after failed verification: %+v", old)
	}
	api.call(http.MethodGet, path, nil, "", http.StatusOK, &app)
	rollback := api.apply(api.plan(path+"/releases/rollback/plan", r2Config{
		"baseGeneration": app.Metadata.Generation, "placementRef": placement, "revisionRef": stable.String(),
	}))
	recovered := work.ID(rollback.Metadata.Uid).String()
	f.waitR4Rollout(recovered)
	f.assertR4Serving(n.engine, appID, placement, recovered, stable.String(), first)
	f.assertR4Shift(edge, recovered, r4EdgeRoute, r4EdgeHost, 2, 4)
	if active := writers(); len(active) != 1 || active[0].ID != original {
		t.Fatalf("rollback must restart only the prior writer: %+v", active)
	}
	body, status, err := run(f.ctx, n, original, nil, "/bin/busybox", "cat", "/data/index.html")
	if err != nil || status != 0 || body != "redeploy-keeps-this\n" {
		t.Fatalf("rollback lost the volume contents: %q (%d, %v)", body, status, err)
	}
}
