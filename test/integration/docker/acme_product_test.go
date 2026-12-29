//go:build integration

package docker_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
	"github.com/testcontainers/testcontainers-go"

	"github.com/codename-dev/codename/internal/adapters/pki"
	agentv1 "github.com/codename-dev/codename/internal/gen/agent/v1"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/testkit"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/internal/transport/egress"
	"github.com/codename-dev/codename/test/integration/routing/acmefixture"
)

// TestProductDockerACME exercises the first order of a fresh resolver. The product plans and applies
// a manual-DNS route to the deployed Docker revision. No route, certificate or observation is seeded.
func TestProductDockerACME(t *testing.T) {
	if os.Getenv("CODENAME_TEST_R4_WORKER") != "1" || os.Getenv("CODENAME_TEST_POSTGRES") != "1" {
		t.Skip("CODENAME_TEST_R4_WORKER=1 CODENAME_TEST_POSTGRES=1")
	}
	t.Setenv("STATE_DIRECTORY", t.TempDir())
	root := buildR2Binaries(t, "../../../cmd/codename-server", "../../../cmd/codename-agent")
	ctx, nodes := testkit.DinDWithOptions(t, testkit.DinDOptions{Prefix: "cn-acme-", SingleNode: true, UnixSocket: true})
	lab := nodes[0]
	engine := must(lab.NewClient())
	t.Cleanup(func() { check(t, engine.Close()) })
	// Use the same HTTPS and WebSocket responder as k3s, under the product fixture's registry name.
	check(t, lab.LoadPinnedImage(ctx, whoami))
	archive := saveFixture(t, ctx, engine, whoami, &container.Config{Entrypoint: []string{"/whoami"}, Cmd: []string{"--port=8080"}})
	image := loadFixtureArchive(t, ctx, []node{{engine: engine}}, archive)
	f := r2Setup(t, ctx, root, image)
	f.directRoutes = true
	f.sql("UPDATE environments SET protected=false WHERE id='00000000-0000-4000-8000-0000000000a3'")
	f.removeSeedR4Slot()
	f.startRolesWithWorker(r2Config{"ReleaseRollouts": true}, nil)
	edge := f.startACMEProductEdge(lab, engine, image)

	zone := newGatewayLabDNS()
	f.routeTXT = zone.verify
	api, intake, key := f.startR4REST(image)
	app := api.declareApplication("acme-product", 0)
	deploy, revision := api.deploy(app, intake, key, image)
	f.waitR4Rollout(deploy.Metadata.Uid.String())
	items := r4WorkloadContainers(t, engine)
	if len(items) != 1 || items[0].State != container.StateRunning || items[0].Labels[k3sRevision] != revision.String() {
		t.Fatal("expected the deployed Docker revision to be the only running workload")
	}
	instance := must(engine.ContainerInspect(ctx, items[0].ID, client.ContainerInspectOptions{})).Container.Config.Hostname
	var group string
	f.query("SELECT group_id::text FROM placements WHERE application_id=$1", &group, app.Metadata.Uid)
	f.wait("the workload reports the deployed serving revision", func() bool {
		var served bool
		f.query(`SELECT EXISTS (SELECT FROM resource_observations WHERE agent_id=$1 AND
jsonb_path_exists(observation, '$.docker_serving_revisions[*] ? (@.revision_id == $revision)', jsonb_build_object('revision',$2::text)))`,
			&served, r2Agent, revision.String())
		return served
	})
	// Reapply the same host. Even when the leaf is reused, the second generation needs its own signed observation.
	var route string
	for generation := 1; generation <= 2; generation++ {
		request := s3DirectRouteRequest("acme-product", app.Metadata.Uid.String(), group, uint64(generation-1))
		plan := api.plan(r4RESTEnv+"/routes/plan", request)
		if generation == 1 {
			if plan.Status == nil || plan.Status.OwnershipChallenge == nil {
				t.Fatal("the first manual-DNS route plan is missing the TXT ownership challenge")
			}
			zone.publish(plan.Status.OwnershipChallenge.TxtName, plan.Status.OwnershipChallenge.TxtValue)
			route = plan.Spec.SubjectRef.Uid.String()
		} else if plan.Spec.SubjectRef.Uid.String() != route || (plan.Status != nil && plan.Status.OwnershipChallenge != nil) {
			t.Fatal("the approved manual-DNS route was not reused")
		}
		operation := api.apply(plan).Metadata.Uid.String()
		f.waitR4Rollout(operation)
		f.assertACMEBackend(operation, route, revision)
		state := assertRouteTLS(t, edge.listener, r4EdgeHost, instance, edge.roots)
		leaf := state.PeerCertificates[0]
		edge.assertIssued(t, state)
		api.assertRouteCertificate(route, operation, r4EdgeHost, generation, leaf, edge.key)
		t.Logf("Docker 제품 라우트 %s, 세대 %d, 리비전 %s, Pebble HTTP-01 발급 및 Traefik 저장 확인. HTTPS·WSS·서명 관측·GET 만료 일치 (일련번호 %x, 만료 %s)",
			route, generation, revision, leaf.SerialNumber, leaf.NotAfter.Format(time.RFC3339))
	}
}

func (f *r2Fixture) assertACMEBackend(operation, route string, revision work.ID) {
	f.t.Helper()
	var raw []byte
	f.query(`SELECT i.canonical_input FROM step_signing_intents i
JOIN signed_envelopes s USING (org_id,operation_id,step_no,sequence_no)
WHERE i.operation_id=$1 AND i.authorized_action='ApplyRoute' AND i.agent_id=$2 AND i.target_id=$3`, &raw, operation, r4EdgeAgent, r4EdgeTarget)
	action := must(agentwire.DecodeEnvelopeInput(raw)).GetApplyRoute()
	backends := action.GetBackends()
	if action.GetRouteId() != route || action.GetHost() != r4EdgeHost || action.GetRemove() ||
		action.GetProfile() != agentv1.RouteProfile_ROUTE_PROFILE_EDGE || len(backends) != 1 ||
		backends[0].GetRevisionId() != revision.String() || backends[0].GetWorkloadTargetId() != r2Target {
		f.t.Fatal("the signed ApplyRoute did not select the deployed revision for the approved host")
	}
}

type acmeProductEdge struct {
	listener, storage, management string
	roots, labCA                  *x509.CertPool
	key                           ed25519.PublicKey
}

func (f *r2Fixture) startACMEProductEdge(lab testkit.DinDNode, engine *client.Client, image work.Digest) acmeProductEdge {
	t := f.t
	t.Helper()
	host := must(client.New(client.FromEnv))
	t.Cleanup(func() { check(t, host.Close()) })
	network := lab.Name + "-net"
	bridge := must(host.NetworkInspect(f.ctx, network, client.NetworkInspectOptions{})).Network
	if !bridge.Internal || len(bridge.IPAM.Config) != 1 {
		t.Fatal("ACME needs the private DinD bridge")
	}
	workload := must(host.ContainerInspect(f.ctx, lab.Name, client.ContainerInspectOptions{})).Container.NetworkSettings.Networks[network].IPAddress
	peer := bridge.IPAM.Config[0].Gateway

	root := filepath.Join(f.root, "r4-edge")
	check(t, os.MkdirAll(filepath.Join(root, "dynamic"), 0o755))
	ca, _ := pem.Decode(must(os.ReadFile(filepath.Join(f.root, "ca.pem"))))
	caKey := ed25519.NewKeyFromSeed(must(os.ReadFile(filepath.Join(f.root, "private/node-ca.seed"))))
	labCA := must(x509.ParseCertificate(ca.Bytes))
	edge := acmeProductEdge{labCA: x509.NewCertPool(), roots: x509.NewCertPool(), storage: t.TempDir()}
	edge.labCA.AddCert(labCA)
	edge.key = f.issueR4EdgeSession(workload.String(), must(pki.New(ca.Bytes, caKey)), ca.Bytes)
	fixture := acmefixture.Bridge{Name: network, Prefix: f.prefix, Labels: edgeAdvisoryLabels(f.prefix), Certs: f.pebbleTLS(labCA, caKey)}
	dnsIP, pebble := fixture.Authorities(t, acmeImage(t, "pebble-challtestsrv"), acmeImage(t, "pebble"))
	edge.management = "https://" + net.JoinHostPort(must(pebble.ContainerIP(f.ctx)), "15000")
	f.wait("the fresh Pebble issuing root", func() bool {
		pem, err := edge.get(f.ctx, "/roots/0")
		if err != nil || !edge.roots.AppendCertsFromPEM(pem) {
			return false
		}
		f.write("r4-edge/issuer.pem", pem, 0o644)
		return true
	})
	proxy := fixture.Edge(t, edgeImage, filepath.Join(root, "dynamic"), edge.storage, "--entrypoints.traefik.address=:9000")
	ip := must(proxy.ContainerIP(f.ctx))
	record := must(json.Marshal(r2Config{"host": r4EdgeHost, "addresses": []string{ip}}))
	req := must(http.NewRequestWithContext(f.ctx, http.MethodPost, "http://"+net.JoinHostPort(dnsIP, "8055")+"/add-a", bytes.NewReader(record)))
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	check(t, err)
	check(t, res.Body.Close())
	if res.StatusCode != http.StatusOK {
		t.Fatalf("private DNS rejected the HTTP-01 address: HTTP %d", res.StatusCode)
	}
	forward := func(port string) string {
		listener, stop, err := egress.LabForwardLoopback(f.ctx, net.JoinHostPort(ip, port))
		check(t, err)
		t.Cleanup(func() { check(t, stop()) })
		return listener
	}
	edge.listener = forward("8443")
	f.runACMEAgent(root, edge.listener, forward("9000"), workload)
	f.startR2Agent(r2Config{
		"role": "workload", "runtime": "docker", "installationId": r2Installation, "targetId": r2Target, "agentId": r2Agent,
		"dockerSocket": strings.TrimPrefix(engine.DaemonHost(), "unix://"),
		"dockerUplink": r2Config{"address": workload, "peers": []string{peer.String(), ip}, "image": fixtureRepo + "@sha256:" + image.String()},
	}, false)
	f.wait("the Docker workload lease", func() bool {
		var leased bool
		f.query(`SELECT EXISTS (SELECT FROM agent_progress_checkpoints
WHERE agent_id=$1 AND docker_workload_lease_until>statement_timestamp())`, &leased, r2Agent)
		return leased
	})
	return edge
}

// Keep the edge's optional public probe off the public DNS. The agent checks the actual local
// Traefik listener with the fresh Pebble root, and uses its separate enrolled CA for mTLS.
func (f *r2Fixture) runACMEAgent(root, listener, api string, workload netip.Addr) {
	f.t.Helper()
	config := r2Config{"role": "edge", "runtime": "docker", "installationId": r2Installation, "targetId": r4EdgeTarget, "agentId": r4EdgeAgent,
		"journalPath": root + "/agent.db", "edge": r2Config{
			"directory": root, "listener": listener, "traefikApi": api, "entryPoint": "public", "acmeResolver": "pebble",
			"probeTimeoutSeconds": 12, "peerRanges": []r2Config{{"address": workload, "first": 32768, "last": 65535}},
		}}
	agent, err := testcontainers.Run(f.ctx, roleImage, testcontainers.CustomizeRequestOption(func(r *testcontainers.GenericContainerRequest) error {
		r.Name, r.Labels = f.prefix+"-acme-agent", edgeAdvisoryLabels(f.prefix)
		r.Entrypoint, r.Cmd = []string{"/agent"}, []string{"--gateway", "https://" + f.gateway}
		r.User = strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
		r.Env = map[string]string{"CODENAME_AGENT_RUNTIME_CONFIG_JSON": string(must(json.Marshal(config))),
			"CODENAME_AGENT_EDGE_SESSION_FILE": root + "/session.json", "SSL_CERT_FILE": root + "/issuer.pem"}
		r.HostConfigModifier = func(c *container.HostConfig) {
			acmefixture.AgentNetwork(c, r4EdgeHost)
			c.Mounts = []mount.Mount{
				{Type: mount.TypeBind, Source: f.root + "/codename-agent", Target: "/agent", ReadOnly: true},
				{Type: mount.TypeBind, Source: f.root + "/ca.pem", Target: f.root + "/ca.pem", ReadOnly: true},
				{Type: mount.TypeBind, Source: root, Target: root},
			}
		}
		return nil
	}))
	testcontainers.CleanupContainer(f.t, agent, testcontainers.StopTimeout(time.Second))
	check(f.t, err)
}

func acmeImage(t *testing.T, name string) string {
	t.Helper()
	for line := range strings.SplitSeq(string(must(os.ReadFile("../../../tools/versions.lock"))), "\n") {
		fields := strings.Split(line, "|")
		if len(fields) >= 4 && fields[0] == "image" && fields[1] == name && strings.HasPrefix(fields[3], "sha256:") {
			return fields[2] + "@" + fields[3]
		}
	}
	t.Fatalf("missing image pin for %s", name)
	return ""
}

func (f *r2Fixture) pebbleTLS(ca *x509.Certificate, caKey ed25519.PrivateKey) string {
	f.t.Helper()
	f.mkdir("pebble", 0o700)
	public, private, err := ed25519.GenerateKey(nil)
	check(f.t, err)
	now := time.Now()
	server := &x509.Certificate{SerialNumber: big.NewInt(45), DNSNames: []string{"pebble"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	f.write("pebble/ca.pem", r2PEM("CERTIFICATE", ca.Raw), 0o644)
	f.write("pebble/server.pem", r2PEM("CERTIFICATE", must(x509.CreateCertificate(nil, server, ca, public, caKey))), 0o644)
	f.write("pebble/server.key", r2PEM("PRIVATE KEY", must(x509.MarshalPKCS8PrivateKey(private))), 0o600)
	return filepath.Join(f.root, "pebble")
}

func (edge acmeProductEdge) get(ctx context.Context, path string) ([]byte, error) {
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: edge.labCA, ServerName: "pebble"}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, edge.management+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Pebble management %s returned HTTP %d", path, res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 32<<10))
}

func (edge acmeProductEdge) assertIssued(t *testing.T, state *tls.ConnectionState) {
	t.Helper()
	leaf := state.PeerCertificates[0]
	intermediates := x509.NewCertPool()
	for _, cert := range state.PeerCertificates[1:] {
		intermediates.AddCert(cert)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: r4EdgeHost, Roots: edge.labCA, Intermediates: intermediates}); err == nil {
		t.Fatal("the route unexpectedly served a certificate trusted by the lab CA")
	}
	var issued struct{ Status string }
	check(t, json.Unmarshal(must(edge.get(t.Context(), "/cert-status-by-serial/"+leaf.SerialNumber.Text(16))), &issued))
	if issued.Status != "Valid" {
		t.Fatalf("Pebble did not issue a valid certificate with serial %x", leaf.SerialNumber)
	}
	data := must(os.ReadFile(filepath.Join(edge.storage, "acme.json")))
	defer clear(data)
	var store map[string]struct {
		Certificates []struct {
			Domain      struct{ Main string }
			Certificate []byte
		}
	}
	check(t, json.Unmarshal(data, &store))
	certs := store["pebble"].Certificates
	if len(certs) != 1 || certs[0].Domain.Main != r4EdgeHost || !samePEMCertificate(certs[0].Certificate, leaf) {
		t.Fatal("Traefik's first ACME order does not match the host and served leaf")
	}
}
