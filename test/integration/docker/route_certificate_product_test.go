//go:build integration

package docker_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/transport/agentwire"
	"github.com/codename-dev/codename/test/fixtures/websocket"
)

func samePEMCertificate(data []byte, leaf *x509.Certificate) bool {
	block, _ := pem.Decode(data)
	return block != nil && block.Type == "CERTIFICATE" && bytes.Equal(block.Bytes, leaf.Raw)
}

// Both product routes serve whoami. Dial the disposable listener directly, preserving Host and SNI.
// A redirect must not substitute another listener or a certificate for either request.
func assertRouteTLS(t *testing.T, address, host, instance string, roots *x509.CertPool) *tls.ConnectionState {
	t.Helper()
	transport := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{
		MinVersion: tls.VersionTLS12, ServerName: host, RootCAs: roots,
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req := must(http.NewRequestWithContext(ctx, http.MethodGet, "https://"+address+"/", nil))
	req.Host = host
	res, err := client.Do(req)
	check(t, err)
	body, err := io.ReadAll(io.LimitReader(res.Body, 8192))
	check(t, res.Body.Close())
	check(t, err)
	// whoami combines a plain-text identity with a dump of the HTTP request (CRLF).
	reply := strings.ReplaceAll(string(body), "\r\n", "\n")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(reply, "Hostname: "+instance+"\n") ||
		!strings.Contains(reply, "\nHost: "+host+"\n") || res.Header.Get("X-Codename-Route-Revision") != "" {
		t.Fatalf("HTTPS %s returned HTTP %d without the expected response from %s: %.512q", host, res.StatusCode, instance, reply)
	}
	leaf := res.TLS.PeerCertificates[0]
	check(t, leaf.VerifyHostname(host))
	assertRouteWebSocket(t, ctx, client, address, host, leaf)
	return res.TLS
}

func assertRouteWebSocket(t *testing.T, ctx context.Context, client *http.Client, address, host string, leaf *x509.Certificate) {
	t.Helper()
	req := must(http.NewRequestWithContext(ctx, http.MethodGet, "https://"+address+"/echo", nil))
	req.Host = host
	key := websocket.NewKey()
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", key)
	res, err := client.Do(req)
	check(t, err)
	defer func() { _ = res.Body.Close() }()
	stream, ok := res.Body.(io.ReadWriteCloser)
	if !ok || res.StatusCode != http.StatusSwitchingProtocols || res.Header.Get("Sec-WebSocket-Accept") != websocket.AcceptKey(key) ||
		!res.TLS.PeerCertificates[0].Equal(leaf) {
		t.Fatalf("WSS %s did not upgrade with the HTTPS leaf: HTTP %d", host, res.StatusCode)
	}
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stop()
	message := "codename-route-" + key
	check(t, websocket.WriteText(stream, message, true))
	if must(websocket.ReadText(stream, false)) != message {
		t.Fatalf("WSS %s did not echo the request frame", host)
	}
}

// The receipt can reconcile the route before the next signed probe supplies the leaf.
// Check the same generation in the signed work, receipt, GET response and node report.
func (a r4REST) assertRouteCertificate(route, operation, host string, generation int, leaf *x509.Certificate, key ed25519.PublicKey) {
	f := a.f
	f.t.Helper()
	var agent, target string
	var digest []byte
	var count, step int
	check(f.t, f.admin.QueryRow(f.ctx, `SELECT i.agent_id::text, i.target_id::text, i.step_no, i.work_digest, count(*) OVER ()
FROM step_signing_intents i JOIN signed_envelopes e USING (org_id,operation_id,step_no,sequence_no)
JOIN work_receipts r USING (org_id,operation_id,step_no,sequence_no)
WHERE i.operation_id=$1 AND i.authorized_action='ApplyRoute' AND i.resource_id=$2 AND i.resource_generation=$3
  AND r.phase='Completed' AND r.result_code IS NULL AND r.observed_generation=i.resource_generation
  AND r.agent_id=i.agent_id AND r.target_id=i.target_id AND r.work_digest=i.work_digest`, operation, route, generation).
		Scan(&agent, &target, &step, &digest, &count))
	if count != 1 {
		f.t.Fatalf("generation %d of route %s had %d completed signed ApplyRoute steps", generation, route, count)
	}
	f.waitWithin(150*time.Second, "GET route "+host+" reports the served leaf expiry "+leaf.NotAfter.Format(time.RFC3339), func() bool {
		var current server.Route
		a.call(http.MethodGet, r4RESTEnv+"/routes/"+route, nil, "", http.StatusOK, &current)
		status := current.Status
		if current.Metadata.Uid.String() != route || current.Spec.Host != host || current.Metadata.Generation != int64(generation) ||
			status == nil || status.Phase != server.CommonPhaseReconciled || status.RouteGeneration == nil || *status.RouteGeneration != generation ||
			status.ObservedGeneration != generation || status.PendingChange != nil || status.PendingOperationRef != nil ||
			status.TlsTermination == nil || *status.TlsTermination != "edge" {
			f.t.Fatalf("GET route %s did not reconcile generation %d on the edge: %+v", host, generation, status)
		}
		return status.LastProbeAt != nil && status.CertificateExpiresAt != nil && status.CertificateExpiresAt.Equal(leaf.NotAfter)
	})
	seen := f.signedRouteObservation(agent, target, route, operation, uint64(generation), key)
	cert := seen.Certificate
	if int(seen.Route.Step) != step || !bytes.Equal(seen.Route.WorkDigest[:], digest) ||
		cert == nil || string(cert.ServerName) != host || cert.LeafSHA256 != sha256.Sum256(leaf.Raw) || !cert.NotAfter.Equal(leaf.NotAfter) {
		f.t.Fatalf("the signed observation for %s generation %d does not match the applied route and served certificate", host, generation)
	}
}

func (f *r2Fixture) signedRouteObservation(agent, target, route, operation string, generation uint64, key ed25519.PublicKey) runtime.ResourceReport {
	f.t.Helper()
	var signed, signature []byte
	check(f.t, f.admin.QueryRow(f.ctx, `SELECT report_signing_bytes,report_signature FROM codename.resource_observations
WHERE agent_id=$1 AND target_id=$2 AND observation->>'resource_id'=$3`, agent, target, route).Scan(&signed, &signature))
	report := must(agentwire.DecodeCommittedObservation(signed, signature))
	seen := must(agentwire.ParseResourceObservation(report, time.Now()))
	if !ed25519.Verify(key, signed, signature) || seen.Agent != r2ID(agent) || seen.Route == nil ||
		seen.Resource != r2ID(route) || seen.Generation != work.Generation(generation) || seen.Route.OperationID != r2ID(operation) {
		f.t.Fatalf("the signed observation did not bind route %s generation %d to operation %s", route, generation, operation)
	}
	return seen
}
