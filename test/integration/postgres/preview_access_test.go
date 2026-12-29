//go:build integration

package postgres_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/signing"
	"github.com/codename-dev/codename/internal/cp/bootstrap"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

type accessLab struct {
	*imageBinding
	lab     *scaleWorker
	scope   previewaccess.Scope
	api     *apiFixture
	path    string
	key     ed25519.PublicKey
	refresh func(context.Context) error
	mu      sync.Mutex
	encoded string
	input   server.PreviewOpenInput
}

// All requests run against the production REST middleware and the ordinary
// API role. The signer reads as codename_signer. The network hop to a private
// Docker peer is covered separately by the edge proxy tests.
func TestPreviewAccess(t *testing.T) {
	b, dsns := newImageBinding(t)
	source := b.setupLivePreview(t)
	head := ports.PullRequestObservation{Number: 71, Open: true, BaseRepositoryID: 34, HeadRepositoryID: 34, BaseBranch: "stable", Head: strings.Repeat("d", 40)}
	if !source.observe(t, head).Admitted {
		t.Fatal("preview admission failed")
	}
	require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, source.actor.ID()))
	h := &hierarchyFixture{apiFixture: &b.apiFixture, admin: b.admin, signerDSN: dsns["signer"], gatewayDSN: dsns["gateway"],
		ref: model.ScopeRef{InstallationID: b.installation, OrganizationID: b.org, ProjectID: b.project}}
	h.workerDSN = dsns["worker"]
	access := &accessLab{imageBinding: b, scope: previewaccess.Scope{Installation: b.installation, Organization: b.org, Zone: "preview.example.test", Enrollment: 1},
		input: server.PreviewOpenInput{Number: head.Number, HeadSha: head.Head}}
	var operation work.ID
	require(t, b.admin.QueryRow(b.ctx, `SELECT pr.environment_id::text,pr.application_id::text,p.id::text,o.id::text,pr.group_id::text,pr.candidate_generation
 FROM codename.preview_instances pr JOIN codename.placements p ON (p.org_id,p.application_id)=(pr.org_id,pr.application_id)
 JOIN codename.operations o ON (o.org_id,o.subject_id,o.trigger_ref)=(pr.org_id,pr.application_id,pr.observation_id)
 WHERE pr.org_id=$1 AND pr.number=71`, b.org).Scan((*stringID)(&h.ref.EnvironmentID), (*stringID)(&h.app),
		(*stringID)(&h.placement), (*stringID)(&operation), (*stringID)(&access.scope.Group), &access.input.Generation))
	revision := b.finalizePreview(t, source, operation, h.app)
	access.lab = h.startRolloutWorker(t, revision, work.RuntimeDocker)
	access.lab.drive(t, operation, 0, 1)
	access.addEdge(t)
	access.start(t)
	access.rejected(t)
	access.report(t, operation)
	require(t, access.refresh(b.ctx))
	locked := access.state(t)
	if len(locked.Routes) != 1 || len(locked.Routes[0].Active) != 0 {
		t.Fatal("first open requires an already locked HTTPS route")
	}
	open := access.open(t)
	share := access.share(t)
	state := access.state(t)
	if _, ok := state.Allows(open, time.Now()); !ok {
		t.Fatal("member not active")
	}
	if _, ok := state.Allows(share, time.Now()); !ok {
		t.Fatal("share not active")
	}
	access.revoke(t, share)
	next := access.state(t)
	if _, ok := next.Allows(share, time.Now()); ok || next.Sequence <= state.Sequence || !slices.Contains(next.Revoked, share.ID) {
		t.Fatal("revocation not published")
	}
	if _, ok := next.Allows(open, time.Now()); !ok {
		t.Fatal("unrelated member lost access")
	}
	access.checkPreviewCLI(t)
	access.checkAudit(t)
	access.disableGroup(t, open)
	access.checkReader(t)
	open = access.open(t)
	head.Open = false
	if !source.observe(t, head).Admitted {
		t.Fatal("close not admitted")
	}
	require(t, access.refresh(b.ctx))
	closed := access.state(t)
	if len(closed.Routes) != 0 || !slices.Contains(closed.Revoked, open.ID) || closed.Sequence <= next.Sequence {
		t.Fatal("retirement failed to revoke access")
	}
	access.api.callHeaders(t, false, "POST", access.path+"/open", b.bearer, access.input, previewHeaders(), 404, nil)
}

func (a *accessLab) addEdge(t *testing.T) {
	t.Helper()
	edge := work.TargetRef{Kind: work.RuntimeDocker, TargetID: newFixtureID(t), AgentID: newFixtureID(t)}
	edgeHost := newFixtureID(t)
	a.exec(t, `WITH server AS (
 INSERT INTO codename.servers(org_id,id,name,roles,network_provider,private_address) VALUES ($1,$2,'preview-edge','{edge}','byo','10.9.0.2')
), target AS (
 INSERT INTO codename.targets(org_id,id,runtime,server_id) VALUES ($1,$3,'docker',$2)
), agent AS (
 INSERT INTO codename.agents(org_id,id,target_id,approved_roles,public_key_fingerprint,delivery_public_key,enrollment_generation,trust_generation,approved_at)
 VALUES ($1,$4,$3,'{edge}',sha256('preview-edge'),sha256(uuid_send($4::uuid)),1,1,now())
)
UPDATE codename.placement_groups SET edge_server_id=$2
 WHERE org_id=$1 AND id=(SELECT group_id FROM codename.placements WHERE org_id=$1 AND id=$5)`,
		a.org, edgeHost, edge.TargetID, edge.AgentID, a.lab.placement)
	a.exec(t, `UPDATE codename.servers SET private_address='10.9.0.8' WHERE org_id=$1 AND id=$2`, a.org, a.server)
	a.lab.connect(t, edge)
	a.scope.Agent = edge.AgentID
}

func (a *accessLab) start(t *testing.T) {
	t.Helper()
	human, err := model.NewSubject(model.SubjectID(a.installation), model.SubjectHuman)
	require(t, err)
	operator, err := model.NewInstallAction(a.installation, human, model.InstallBootstrap)
	require(t, err)
	deps := bootstrap.IdentityAPIDependencies(a.auth, a.backend, operator)
	deps.HierarchyInstallation = a.installation
	var seed [32]byte
	rand.Read(seed[:])
	key, err := signing.NewEd25519(seed[:])
	require(t, err)
	deps.PreviewAccess, a.refresh = bootstrap.PreviewAccessFixture(a.lab.signer, a.scope, key, func(encoded string) error {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.encoded = encoded
		return nil
	})
	a.key = deps.PreviewAccess.Key
	listener, err := (&net.ListenConfig{}).Listen(a.ctx, "tcp", "127.0.0.1:0")
	require(t, err)
	address := listener.Addr().String()
	require(t, listener.Close())
	dir := t.TempDir()
	require(t, os.Chmod(dir, 0o700))
	ctx, cancel := context.WithCancel(a.ctx)
	t.Cleanup(cancel)
	api, err := bootstrap.StartAPI(ctx, bootstrap.APIConfig{ManagementAddress: address, ManagementOrigin: "https://" + address,
		BootstrapSocket: filepath.Join(dir, "local.sock"), TLSTermination: "edge", AccessProfile: "local", IsolationProfile: "standard"}, deps)
	require(t, err)
	t.Cleanup(func() { cancel(); require(t, api.Wait()) })
	a.api = &apiFixture{ctx: a.ctx, origin: "http://" + address, management: &http.Client{Timeout: 6 * time.Second}}
	a.path = a.orgPath + "/projects/" + a.project.String() + "/preview-groups/" + a.scope.Group.String() + "/access"
	require(t, a.refresh(a.ctx))
}

func (a *accessLab) state(t *testing.T) previewaccess.State {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	state, err := previewaccess.VerifyState(a.encoded, a.key, time.Now())
	require(t, err)
	if state.Scope != a.scope {
		t.Fatal("wrong state scope")
	}
	return state
}

func previewHeaders() map[string]string { return map[string]string{"Idempotency-Key": rand.Text()} }

func (a *accessLab) rejected(t *testing.T) {
	t.Helper()
	a.api.call(t, false, "GET", a.path, "", nil, 401, nil)
	a.api.call(t, false, "GET", strings.Replace(a.path, a.scope.Group.String(), newFixtureID(t).String(), 1), a.bearer, nil, 404, nil)
	a.api.call(t, false, "GET", strings.Replace(a.path, a.project.String(), newFixtureID(t).String(), 1), a.bearer, nil, 404, nil)
	bad := a.input
	bad.Generation++
	a.api.callHeaders(t, false, "POST", a.path+"/open", a.bearer, bad, previewHeaders(), 404, nil)
	bad = a.input
	bad.HeadSha = strings.Repeat("b", 40)
	a.api.callHeaders(t, false, "POST", a.path+"/open", a.bearer, bad, previewHeaders(), 404, nil)
	// Completed deployment alone does not furnish a signed private uplink.
	a.api.callHeaders(t, false, "POST", a.path+"/open", a.bearer, a.input, previewHeaders(), 422, nil)
	var active int
	require(t, a.admin.QueryRow(a.ctx, `SELECT count(*) FROM codename.preview_access_issuances WHERE org_id=$1 AND revoked_at IS NULL`, a.org).Scan(&active))
	if active != 0 {
		t.Fatal("unsigned issue was not withdrawn")
	}
	require(t, a.refresh(a.ctx))
	if len(a.state(t).Routes) != 0 {
		t.Fatal("unsigned route")
	}
}

func (a *accessLab) open(t *testing.T) previewaccess.Ticket {
	t.Helper()
	var status server.PreviewAccessStatus
	a.api.call(t, false, "GET", a.path, a.bearer, nil, 200, &status)
	if !status.CanShare || len(status.Targets) != 1 || status.Targets[0].Host != "pr-71-built-preview."+a.scope.Zone ||
		work.ID(status.Targets[0].EnvironmentRef) != a.lab.ref.EnvironmentID || work.ID(status.Targets[0].ApplicationRef) != a.lab.app {
		t.Fatal("wrong preview metadata")
	}
	headers := previewHeaders()
	var issued server.IssuedPreviewAccess
	a.api.callHeaders(t, false, "POST", a.path+"/open", a.bearer, a.input, headers, 200, &issued)
	a.api.callHeaders(t, false, "POST", a.path+"/open", a.bearer, a.input, headers, 409, nil)
	ticket, err := previewaccess.VerifyTicket(issued.Token, a.key, time.Now())
	require(t, err)
	if ticket.Kind != previewaccess.Member || ticket.Candidate.Host != issued.Host || ticket.Candidate.Generation != a.input.Generation ||
		ticket.ExchangeBefore-ticket.Issued > time.Minute.Microseconds() {
		t.Fatal("member binding")
	}
	return ticket
}

func (a *accessLab) proof(t *testing.T, action model.Action, input any) map[string]string {
	t.Helper()
	raw, err := json.Marshal(input)
	require(t, err)
	proof := a.supplyStepUp(t, ports.ActionIntent{Action: action, Digest: sha256.Sum256(raw), Resource: ports.ScopedResource{
		Scope: model.ScopeRef{InstallationID: a.installation, OrganizationID: a.org, ProjectID: a.project}, Resource: work.ResourceRef{ID: a.scope.Group}}})
	headers := previewHeaders()
	headers["Codename-Step-Up"] = proof
	return headers
}

func (a *accessLab) share(t *testing.T) previewaccess.Ticket {
	t.Helper()
	input := server.PreviewShareInput{Number: a.input.Number, Generation: a.input.Generation, HeadSha: a.input.HeadSha, TtlSeconds: 604800}
	bad := previewHeaders()
	bad["Codename-Step-Up"] = strings.Repeat("A", 43)
	a.api.callHeaders(t, false, "POST", a.path+"/share", a.bearer, input, bad, 403, nil)
	headers := a.proof(t, "sharePreview", input)
	var issued server.IssuedPreviewAccess
	a.api.callHeaders(t, false, "POST", a.path+"/share", a.bearer, input, headers, 200, &issued)
	a.api.callHeaders(t, false, "POST", a.path+"/share", a.bearer, input, headers, 409, nil)
	ticket, err := previewaccess.VerifyTicket(issued.Token, a.key, time.Now())
	require(t, err)
	if ticket.Kind != previewaccess.Share || ticket.Subject != (work.ID{}) || ticket.ExchangeBefore != ticket.Expires || ticket.Expires != ticket.Candidate.Expires {
		t.Fatal("share must stop at preview TTL")
	}
	var status server.PreviewAccessStatus
	a.api.call(t, false, "GET", a.path, a.bearer, nil, 200, &status)
	if len(status.Targets) != 1 || len(status.Targets[0].Links) != 1 || status.Targets[0].Links[0].Id != issued.Id {
		t.Fatal("missing share metadata")
	}
	return ticket
}

func (a *accessLab) revoke(t *testing.T, issued previewaccess.Ticket) {
	t.Helper()
	input := server.PreviewRevokeInput{Number: a.input.Number, Generation: a.input.Generation, HeadSha: a.input.HeadSha, LinkRef: server.UID(issued.ID)}
	headers := a.proof(t, "revokePreview", input)
	var revoked server.RevokedPreviewAccess
	for range 2 {
		a.api.callHeaders(t, false, "POST", a.path+"/revoke", a.bearer, input, headers, 200, &revoked)
		if revoked.Id != input.LinkRef || revoked.RevokedAt.IsZero() {
			t.Fatal("withdrawal not recorded")
		}
	}
}

func (a *accessLab) checkAudit(t *testing.T) {
	t.Helper()
	var count int
	var safe bool
	require(t, a.admin.QueryRow(a.ctx, `SELECT count(DISTINCT action),bool_and(NOT safe_fields ?| ARRAY['token','cookie','url'])
 FROM codename.audit_events WHERE org_id=$1 AND safe_fields ? 'issuanceId'`, a.org).Scan(&count, &safe))
	if !safe || count != 4 {
		t.Fatal("incomplete audit or credential recorded")
	}
}

func (a *accessLab) checkReader(t *testing.T) {
	t.Helper()
	a.exec(t, `INSERT INTO codename.project_grants(org_id,project_id,user_id,access)
 SELECT org_id,$2,user_id,'read' FROM codename.memberships WHERE org_id=$1 AND role='admin'`, a.org, a.project)
	a.exec(t, `UPDATE codename.memberships SET role='member' WHERE org_id=$1`, a.org)
	var status server.PreviewAccessStatus
	a.api.call(t, false, "GET", a.path, a.bearer, nil, 200, &status)
	if status.CanShare || len(status.Targets) != 1 || len(status.Targets[0].Links) != 0 {
		t.Fatal("reader could manage links")
	}
	var issued server.IssuedPreviewAccess
	a.api.callHeaders(t, false, "POST", a.path+"/open", a.bearer, a.input, previewHeaders(), 200, &issued)
	ticket, err := previewaccess.VerifyTicket(issued.Token, a.key, time.Now())
	require(t, err)
	if _, ok := a.state(t).Allows(ticket, time.Now()); !ok {
		t.Fatal("reader could not open")
	}
	a.withdrawProjectGrant(t)
	require(t, a.refresh(a.ctx))
	if _, ok := a.state(t).Allows(ticket, time.Now()); ok || !slices.Contains(a.state(t).Revoked, ticket.ID) {
		t.Fatal("withdrawn project grant still authorized")
	}
	a.api.call(t, false, "GET", a.path, a.bearer, nil, 404, nil)
	a.exec(t, `UPDATE codename.memberships SET role='admin' WHERE org_id=$1`, a.org)
}

// The API's RLS identity must be able to withdraw a different reader's
// grant and atomically advance the durable revocation sequence.
func (a *accessLab) withdrawProjectGrant(t *testing.T) {
	t.Helper()
	admin := newFixtureID(t)
	a.exec(t, `WITH account AS (
 INSERT INTO codename.users(id,installation_id,account_name,password_phc,mfa_ciphertext)
 VALUES ($1,$2,'preview-admin','$argon2id$invalid',sha256(uuid_send($1))) RETURNING id)
 INSERT INTO codename.memberships(org_id,user_id,role) SELECT $3,id,'admin' FROM account`, admin, a.installation, a.org)
	tx, err := a.admin.Begin(a.ctx)
	require(t, err)
	defer func() { _ = tx.Rollback(a.ctx) }()
	_, err = tx.Exec(a.ctx, "SET LOCAL ROLE codename_api")
	require(t, err)
	_, err = tx.Exec(a.ctx, `SELECT set_config('app.org_id',$1,true),set_config('app.subject_id',$2,true),set_config('app.installation_id',$3,true)`, a.org.String(), admin.String(), a.installation.String())
	require(t, err)
	tag, err := tx.Exec(a.ctx, `UPDATE codename.project_grants SET revoked_at=now() WHERE org_id=$1 AND project_id=$2`, a.org, a.project)
	require(t, err)
	if tag.RowsAffected() != 1 {
		t.Fatal("project grant was not withdrawn")
	}
	require(t, tx.Commit(a.ctx))
}

func (a *accessLab) disableGroup(t *testing.T, old previewaccess.Ticket) {
	t.Helper()
	a.exec(t, "UPDATE codename.preview_groups SET auto_deploy=false WHERE org_id=$1 AND id=$2", a.org, a.scope.Group)
	require(t, a.refresh(a.ctx))
	state := a.state(t)
	if len(state.Routes) > 0 || !slices.Contains(state.Revoked, old.ID) {
		t.Fatal("disabled group retained access")
	}
	a.api.callHeaders(t, false, "POST", a.path+"/open", a.bearer, a.input, previewHeaders(), 404, nil)
	a.exec(t, "UPDATE codename.preview_groups SET auto_deploy=true WHERE org_id=$1 AND id=$2", a.org, a.scope.Group)
	require(t, a.refresh(a.ctx))
	if _, ok := a.state(t).Allows(old, time.Now()); ok {
		t.Fatal("group reactivation restored an old session")
	}
}

// The fixture node signs the Docker serving extension from its real approved
// work. The signer must see this same resource, slot, image and session floor.
func (a *accessLab) report(t *testing.T, operation work.ID) {
	t.Helper()
	var encoded, digest []byte
	var agent, service work.ID
	var generation, counter uint64
	var step int32
	require(t, a.admin.QueryRow(a.ctx, `SELECT i.canonical_input,i.work_digest,i.agent_id::text,i.resource_id::text,i.resource_generation,i.step_no,cp.counter
 FROM codename.step_signing_intents i JOIN codename.agent_progress_checkpoints cp ON (cp.org_id,cp.agent_id)=(i.org_id,i.agent_id)
 WHERE i.org_id=$1 AND i.operation_id=$2 AND i.authorized_action='EnsureRevision'`, a.org, operation).
		Scan(&encoded, &digest, (*stringID)(&agent), (*stringID)(&service), &generation, &step, &counter))
	msg := new(agentwire.WorkInput)
	require(t, agentwire.Decode(encoded, msg))
	revision := msg.GetEnsureRevision()
	if revision == nil || len(revision.Ports) != 1 || revision.Ports[0].Port > 65535 || step < 0 {
		t.Fatal("unexpected approved workload")
	}
	stack, err := agentwire.ReadDockerStack(revision)
	require(t, err)
	image := work.Digest(revision.Image.Digest)
	base := runtime.DockerSpecDigestWithTmpfs(revision.Image.Repository, image, uint16(revision.Ports[0].Port), revision.GetRestartOrdinal(), 0, nil, revision.GetSettings().GetTmpfsPaths())
	resource := work.ResourceRef{ID: service, Generation: work.Generation(generation)}
	replica := runtime.DockerReplica{Resource: resource, InstanceID: strings.Repeat("c", 64), Running: true, PlacementID: a.lab.placement, RevisionID: a.lab.revision,
		Slot: revision.Slot, ImageDigest: image, SpecDigest: runtime.DockerStackDigest(base, stack), RestartOrdinal: revision.GetRestartOrdinal(), Uplink: netip.MustParseAddrPort("10.9.0.8:27100")}
	seen := agentwire.RuntimeObservation(resource, runtime.Observation{Ready: true, ObservedAt: time.Now(), Conditions: []work.ResourceCondition{work.ResourceReady}, Docker: []runtime.DockerReplica{replica}},
		runtime.AppliedResource{Generation: resource.Generation, RevisionID: a.lab.revision, RestartOrdinal: replica.RestartOrdinal, OperationID: operation, Step: work.StepNumber(step), WorkDigest: work.Digest(digest)})
	node := a.lab.nodes[agent.String()]
	challenge := work.SessionChallenge(node.session)
	seen.Sequence = node.sequence + 100
	seen.ReportProof = &agentwire.ReportProof{AgentId: agent.String(), SessionId: node.session.String(), KeyId: node.keyID, JournalCounter: counter, ReportSequence: seen.Sequence, SessionChallenge: challenge[:]}
	data, err := agentwire.SigningInput(seen)
	require(t, err)
	seen.ReportProof.Signature = ed25519.Sign(node.key, data)
	parsed, err := agentwire.ParseResourceObservation(seen, time.Now())
	require(t, err)
	if !parsed.DockerServing {
		t.Fatal("Docker snapshot missing")
	}
	a.exec(t, `UPDATE codename.agent_progress_checkpoints SET docker_serving_capable=true,
  observation_lease_until=now()+interval '3 minutes',observation_heartbeat_sequence=$2::bigint+1 WHERE agent_id=$1`, agent, seen.Sequence)
	a.exec(t, `INSERT INTO codename.agent_observation_watermarks(org_id,agent_id,session_id,heartbeat_sequence,resource_id,observation_sequence,validated_at)
  VALUES ($1,$2,$3,$5::bigint+1,$4,$5,now()) ON CONFLICT (org_id,agent_id,resource_id) DO UPDATE
  SET heartbeat_sequence=excluded.heartbeat_sequence,observation_sequence=excluded.observation_sequence,session_id=excluded.session_id`,
		a.org, agent, node.session, service, seen.Sequence)
	a.exec(t, `INSERT INTO codename.resource_observations
 (org_id,target_id,agent_id,observation_seq,observed_at,trust_generation,observation,report_counter,report_content_digest,report_digest,
  report_signing_bytes,report_key_id,report_signature,report_session_id)
 VALUES ($1,$2,$3,$4,now(),1,jsonb_build_object('resource_id',$5::text),$6,sha256($7::bytea),sha256($7::bytea),$7,$8,$9,$10)`,
		a.org, node.target.TargetID, agent, seen.Sequence, service.String(), counter, data, node.keyID, seen.ReportProof.Signature, node.session)
}
