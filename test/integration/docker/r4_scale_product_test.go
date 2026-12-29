//go:build integration

package docker_test

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/pki"
	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// Each additional workload has its own target, identity, journal and Docker
// daemon. The server IDs sort after the seeded host in slot order.
func (f *r2Fixture) startScaleNode(index int, engine *client.Client, address, peer string, image work.Digest) {
	f.t.Helper()
	dir := "scale-" + strconv.Itoa(index)
	f.mkdir(dir, 0o700)
	serverID := fmt.Sprintf("00000000-0000-4000-8000-000000000%d01", index)
	target := scaleTarget(index + 1)
	agent := fmt.Sprintf("00000000-0000-4000-8000-000000000%d03", index)
	ca, _ := pem.Decode([]byte(f.source(filepath.Join(f.root, "ca.pem"))))
	root := ed25519.NewKeyFromSeed(must(os.ReadFile(filepath.Join(f.root, "private/node-ca.seed"))))
	issuer := must(pki.New(ca.Bytes, root))
	public, key, err := ed25519.GenerateKey(nil)
	check(f.t, err)
	now := time.Now().UTC().Truncate(time.Second)
	cert, _, err := issuer.Issue(ports.PeerIdentity{InstallationID: r2ID(r2Installation), OrganizationID: r2ID(r2Org),
		AgentID: r2ID(agent), TargetID: r2ID(target)}, 2, 1, [32]byte(public), now.Add(-time.Minute), now.Add(time.Hour))
	check(f.t, err)
	leaf := must(x509.ParseCertificates(cert.ChainDER))[0]
	f.write(dir+"/node.pem", append(r2PEM("CERTIFICATE", leaf.Raw), r2PEM("CERTIFICATE", ca.Bytes)...), 0o600)
	f.write(dir+"/node.key", r2PEM("PRIVATE KEY", must(x509.MarshalPKCS8PrivateKey(key))), 0o600)
	f.sql(`INSERT INTO servers(org_id,id,name,roles,network_provider,private_address)
VALUES ($1,$2,$3,'{workload}','byo',$4)`, r2Org, serverID, dir, address)
	f.sql("INSERT INTO targets(org_id,id,runtime,server_id) VALUES ($1,$2,'docker',$3)", r2Org, target, serverID)
	f.seedR4Identity(agent, target, "workload", public, leaf, cert.ChainDER)
	f.sql(`INSERT INTO placement_group_targets(org_id,group_id,target_id,runtime)
SELECT org_id,id,$1,'docker' FROM placement_groups WHERE name='group-a'`, target)
	f.startWorkloadAgent(r2Config{
		"role": "workload", "runtime": "docker", "installationId": r2Installation, "targetId": target, "agentId": agent,
		"dockerSocket": strings.TrimPrefix(engine.DaemonHost(), "unix://"),
		"dockerUplink": r2Config{"address": address, "peers": []string{peer}, "image": fixtureRepo + "@sha256:" + image.String()},
	}, dir, false)
}

func scaleTarget(slot int) string {
	if slot == 1 {
		return r2Target
	}
	return fmt.Sprintf("00000000-0000-4000-8000-000000000%d02", slot-1)
}

type r4Scale struct {
	*r2Fixture
	nodes     [3]node
	placement string
	edge      r4Edge
}

func TestR4ProductDockerScaleRecovery(t *testing.T) {
	testkit.WithLiveTimeout(t, 12*time.Minute)
	f, edge, nodes, first, second, _ := startR4DockerCluster(t, false, false, 3)
	api, intake, key := f.startR4REST(first, second)
	app := api.declareApplication("r4-docker-scale", 0)
	appID := work.ID(app.Metadata.Uid).String()
	path := r4RESTEnv + "/applications/" + appID
	f.seedR4EdgeRoute(appID, r4EdgeRoute, r4EdgeHost)
	var placement string
	f.query("SELECT id::text FROM placements WHERE application_id=$1", &placement, appID)
	lab := r4Scale{f, nodes, placement, edge}
	initial, revision := api.deploy(app, intake, key, first)
	f.waitR4Rollout(work.ID(initial.Metadata.Uid).String())
	scale := func(before, after int, phase string) string {
		t.Helper()
		api.call(http.MethodGet, path, nil, "", http.StatusOK, &app)
		plan := api.plan(path+"/scale/plan", r2Config{"baseGeneration": app.Metadata.Generation, "placementRef": placement, "replicas": after})
		if len(plan.Status.Diff) != 1 || plan.Status.Diff[0].Before == nil || plan.Status.Diff[0].Before.Text != strconv.Itoa(before) ||
			plan.Status.Diff[0].After == nil || plan.Status.Diff[0].After.Text != strconv.Itoa(after) {
			t.Fatalf("scale %d to %d: %+v", before, after, plan.Status.Diff)
		}
		op := work.ID(api.apply(plan).Metadata.Uid).String()
		t.Logf("scale %d to %d operation %s", before, after, op)
		f.waitR4Phase(op, phase, 90*time.Second)
		return op
	}
	grow := scale(1, 3, "Succeeded")
	lab.route(grow, revision, 3, 3)
	original := lab.copies(revision, 0, 1, 2, 3)
	active := lab.assignments(0, 1, 2, 3)
	third := nodes[2].engine
	items := r4WorkloadContainers(t, third)
	// A stopped container with a conflicting owner causes a real rejection
	// before any mutation. The actual third replica stays running.
	labels := maps.Clone(items[0].Labels)
	labels["codename.example/organization"] = r2Installation
	conflict := must(third.ContainerCreate(f.ctx, client.ContainerCreateOptions{
		Image: items[0].ImageID, Config: &container.Config{Labels: labels}, HostConfig: &container.HostConfig{NetworkMode: "none"},
	}))
	partial := scale(3, 1, "PartiallyApplied")
	must(third.ContainerRemove(f.ctx, conflict.ID, client.ContainerRemoveOptions{}))
	lab.receipt(partial, 4, 2, revision, 0, true, "")
	lab.receipt(partial, 5, 3, revision, 0, true, "E-RES-002")
	if lab.copies(revision, 0, 1, 3) != [3]string{original[0], "", original[2]} ||
		lab.assignments(1, 1, 3) != [3]string{active[0], "", active[2]} {
		t.Fatal("partial removal changed the kept or rejected slot")
	}
	lab.route(partial, revision, 4, 1)
	retry := scale(2, 1, "Succeeded")
	var repeated bool
	f.query("SELECT EXISTS (SELECT FROM step_signing_intents WHERE operation_id=$1 AND step_no=4)", &repeated, retry)
	if repeated {
		t.Fatal("retry attempted to retire slot 2 again")
	}
	frame := lab.receipt(retry, 5, 3, revision, 0, true, "")
	lab.replayRemoval(retry, frame, 2)
	if lab.copies(revision, 0, 1) != [3]string{original[0]} || lab.assignments(2, 1) != [3]string{active[0]} {
		t.Fatal("retry or duplicate removal changed the surviving slot")
	}
	lab.route(retry, revision, 5, 1)
	api.call(http.MethodGet, path, nil, "", http.StatusOK, &app)
	restart := api.apply(api.plan(path+"/restart/plan", r2Config{"baseGeneration": app.Metadata.Generation, "placementRef": placement}))
	f.waitR4Rollout(work.ID(restart.Metadata.Uid).String())
	restarted := lab.copies(revision, 1, 1)
	lab.route(work.ID(restart.Metadata.Uid).String(), revision, 6, 1)
	regrow := scale(1, 3, "Succeeded")
	lab.route(regrow, revision, 7, 3)
	lab.replayRemoval(retry, frame, 3)
	if lab.copies(revision, 1, 1, 2, 3)[0] != restarted[0] || lab.assignments(2, 1, 2, 3)[0] != active[0] {
		t.Fatal("growth after restart replaced the surviving slot")
	}
	shrink := scale(3, 1, "Succeeded")
	lab.route(shrink, revision, 8, 1)
	lab.receipt(shrink, 4, 2, revision, 1, true, "")
	lab.receipt(shrink, 5, 3, revision, 1, true, "")
	lab.assignments(4, 1)
	lab.copies(revision, 1, 1)
	denied := scale(1, 3, "PartiallyApplied")
	lab.route(denied, revision, 9, 1)
	lab.receipt(denied, 4, 2, revision, 1, false, "E-AGENT-003")
	reserved := lab.assignments(4, 1, 2, 3)
	if lab.copies(revision, 1, 1) != restarted {
		t.Fatal("refused growth affected the serving instance")
	}
	api.call(http.MethodGet, path, nil, "", http.StatusOK, &app)
	op, next := api.deploy(app, intake, key, second)
	f.waitR4Rollout(work.ID(op.Metadata.Uid).String())
	lab.route(work.ID(op.Metadata.Uid).String(), next, 10, 3)
	lab.copies(next, 0, 1, 2, 3)
	if next == revision || lab.assignments(4, 1, 2, 3) != reserved {
		t.Fatal("new revision recovery changed reservations")
	}
}

func (lab r4Scale) route(operation string, revision work.ID, generation uint64, replicas int) {
	lab.t.Helper()
	// Every shift in the same operation has the same route generation. Wait
	// for the last shift, not the first host's intermediate backend set.
	step := 4*replicas - 2
	lab.wait("final signed edge shift", func() bool {
		var seen bool
		lab.query(`SELECT EXISTS (SELECT FROM resource_observations WHERE agent_id=$1
 AND observation->>'resource_id'=$2 AND observation->>'applied_operation_id'=$3
 AND (observation->>'applied_step')::int=$4)`, &seen, r4EdgeAgent, r4EdgeRoute, operation, step)
		return seen
	})
	lab.assertR4ShiftSize(lab.edge, operation, r4EdgeRoute, r4EdgeHost, step, generation, replicas)
	lab.assertR4RouteObservation(lab.edge, operation, r4EdgeRoute, generation)
	targets := make([]string, replicas)
	for i := range targets {
		targets[i] = scaleTarget(i + 1)
	}
	lab.assertR4BoundBackends(lab.edge, operation, revision.String(), lab.placement, step, targets)
}

func (lab r4Scale) assignments(retired int, active ...int) [3]string {
	lab.t.Helper()
	rows := must(lab.admin.Query(lab.ctx, `SELECT a.slot,a.id::text || '/' || a.reservation_id::text,a.target_id::text,
       a.retired_at IS NOT NULL,r.released_at IS NOT NULL
FROM assignments a JOIN runtime_reservations r ON (r.org_id,r.id,r.target_id)=(a.org_id,a.reservation_id,a.target_id)
WHERE a.placement_id=$1 ORDER BY a.slot`, lab.placement))
	defer rows.Close()
	var ids [3]string
	var live []int
	closed := 0
	for rows.Next() {
		var slot int
		var id, target string
		var removed, released bool
		check(lab.t, rows.Scan(&slot, &id, &target, &removed, &released))
		if removed != released || slot < 1 || slot > len(ids) || target != scaleTarget(slot) {
			lab.t.Fatalf("slot %d target %s retired=%t released=%t", slot, target, removed, released)
		}
		if removed {
			closed++
		} else {
			live = append(live, slot)
			ids[slot-1] = id
		}
	}
	check(lab.t, rows.Err())
	var reserved int
	lab.query("SELECT count(*) FROM runtime_reservations WHERE released_at IS NULL", &reserved)
	if !slices.Equal(active, live) || closed != retired || reserved != len(active) {
		lab.t.Fatalf("active slots %v, retired %d, reserved %d, want %v, %d, %d", live, closed, reserved, active, retired, len(active))
	}
	return ids
}

func (lab r4Scale) copies(revision work.ID, ordinal int, running ...int) [3]string {
	lab.t.Helper()
	var ids [3]string
	for i, n := range lab.nodes {
		slot := i + 1
		all := must(n.engine.ContainerList(lab.ctx, client.ContainerListOptions{All: true})).Items
		if !slices.Contains(running, slot) {
			if len(all) != 0 {
				lab.t.Fatalf("node %d has %d containers after retirement", slot, len(all))
			}
			continue
		}
		if len(all) != 2 {
			lab.t.Fatalf("node %d has %d containers, want one workload and its uplink", slot, len(all))
		}
		copy, uplink := all[0], all[1]
		if copy.Labels["codename.example/uplink-resource"] != "" {
			copy, uplink = uplink, copy
		}
		labels := copy.Labels
		if copy.State != container.StateRunning || uplink.State != container.StateRunning ||
			uplink.Labels["codename.example/uplink-container"] != copy.ID ||
			labels["codename.example/slot"] != strconv.Itoa(slot) || labels["codename.example/target"] != scaleTarget(slot) ||
			labels["codename.example/placement"] != lab.placement || labels["codename.example/revision"] != revision.String() ||
			labels["codename.example/instance"] != strconv.Itoa(ordinal) {
			lab.t.Fatalf("node %d: incorrect workload %v or uplink %v", slot, labels, uplink.Labels)
		}
		ids[i] = copy.ID
	}
	return ids
}

func (lab r4Scale) receipt(operation string, step, slot int, revision work.ID, ordinal uint64, retiring bool, code string) []byte {
	lab.t.Helper()
	var signed, signature, input, chain []byte
	check(lab.t, lab.admin.QueryRow(lab.ctx, `
SELECT r.report_signing_bytes,r.report_signature,i.canonical_input,c.certificate_chain_der
FROM work_receipts r JOIN step_signing_intents i USING (org_id,operation_id,step_no,sequence_no)
JOIN signed_envelopes e USING (org_id,operation_id,step_no,sequence_no)
JOIN agent_certificates c ON (c.org_id,c.agent_id)=(i.org_id,i.agent_id)
JOIN work_receipts route ON (route.org_id,route.operation_id)=(i.org_id,i.operation_id)
 AND route.step_no=2 AND route.phase='Completed' AND route.result_code IS NULL AND route.committed_at<=e.signed_at
WHERE r.operation_id=$1 AND r.step_no=$2 AND r.phase IN ('Completed','Rejected')`, operation, step).
		Scan(&signed, &signature, &input, &chain))
	receipt := must(agentwire.DecodeCommittedReceipt(signed, signature))
	phase := agentwire.Completed
	if code != "" {
		phase = agentwire.Rejected
	}
	key := must(x509.ParseCertificates(chain))[0].PublicKey.(ed25519.PublicKey)
	if !ed25519.Verify(key, signed, signature) || receipt.TargetId != scaleTarget(slot) ||
		receipt.OperationId != operation || receipt.Step != uint32(step) || receipt.ReceiptPhase != phase || receipt.Code != code {
		lab.t.Fatalf("slot %d step %d: incorrect %s receipt, code %q", slot, step, receipt.ReceiptPhase, receipt.Code)
	}
	action := must(agentwire.DecodeEnvelopeInput(input))
	if retiring {
		if retire := action.GetRetireRevision(); retire.GetRevisionId() != revision.String() || retire.GetRestartOrdinal() != ordinal {
			lab.t.Fatalf("slot %d: wrong retirement %v", slot, retire)
		}
	} else if ensure := action.GetEnsureRevision(); ensure.GetRevisionId() != revision.String() || ensure.GetRestartOrdinal() != ordinal || ensure.GetSlot() != uint32(slot) {
		lab.t.Fatalf("slot %d: wrong growth %v", slot, ensure)
	}
	return must(agentwire.Encode(receipt))
}

// Submit the node's actual signed frame again through the gateway inbox.
func (lab r4Scale) replayRemoval(operation string, frame []byte, copies int) {
	lab.t.Helper()
	gateway := must(postgres.Open(lab.ctx, lab.dsns["gateway"], postgres.Gateway, 1))
	defer gateway.Close()
	check(lab.t, gateway.InsertReceipt(lab.ctx, r2ID(r2Org), frame))
	lab.wait("duplicate removal accepted once", func() bool {
		var processed int
		var valid bool
		check(lab.t, lab.admin.QueryRow(lab.ctx, `
SELECT count(i.processed_at), count(a.request_id)=0 AND
  (SELECT count(*) FROM work_receipts WHERE operation_id=$2 AND step_no=5 AND phase='Completed')=1
FROM receipt_inbox i LEFT JOIN audit_events a
 ON (a.org_id,a.request_id,a.action,a.result)=(i.org_id,i.id,'agent.receipt','denied')
WHERE i.frame=$1`, frame, operation).Scan(&processed, &valid))
		if !valid {
			lab.t.Fatal("the replay was denied or settled the same retirement twice")
		}
		return processed == copies
	})
}
