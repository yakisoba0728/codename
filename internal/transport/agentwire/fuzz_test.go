package agentwire

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	agentv1 "github.com/codename-dev/codename/internal/gen/agent/v1"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
	"google.golang.org/protobuf/proto"
)

var (
	fuzzNow      = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	fuzzResource = work.ResourceRef{ID: work.ID{1}, Generation: 2, Fence: 3}
	fuzzDNSName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
)

// fuzzParse decodes raw into an observation and runs parse twice. It fails on a
// panic, a changed input, a result or error that differs between runs, and an
// error outside allowed. ok reports a successful parse of a canonical report.
func fuzzParse[R any](t *testing.T, raw []byte, parse func(*Observation, time.Time) (R, error), allowed ...error) (report *Observation, got R, ok bool) {
	t.Helper()
	report = new(Observation)
	if Decode(raw, report) != nil {
		return nil, got, false
	}
	before := workcodec.Clone(report)
	got, err := parse(report, fuzzNow)
	again, errAgain := parse(report, fuzzNow)
	if !proto.Equal(before, report) {
		t.Fatalf("parser changed its input")
	}
	if !errors.Is(err, errAgain) || !reflect.DeepEqual(got, again) {
		t.Fatalf("parser is not deterministic: (%+v, %v) then (%+v, %v)", got, err, again, errAgain)
	}
	if err == nil {
		return report, got, true
	}
	if !slices.ContainsFunc(allowed, func(want error) bool { return errors.Is(err, want) }) {
		t.Fatalf("undocumented error %T: %v", err, err)
	}
	var zero R
	if !reflect.DeepEqual(got, zero) {
		t.Fatalf("error %v returned a partial result %+v", err, got)
	}
	return nil, got, false
}

func addObservationSeeds(f *testing.F, reports ...*Observation) {
	f.Helper()
	for _, report := range reports {
		data, err := Encode(report)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(nil))
	f.Add(bytes.Repeat([]byte{0xff}, 1<<15))
}

func mutated(report *Observation, change func(*Observation)) *Observation {
	clone := workcodec.Clone(report)
	change(clone)
	return clone
}

// withSecondResource is the nearest a canonical report comes to a duplicate entry: the codec refuses equal keys.
func withSecondResource(report *Observation) *Observation {
	return mutated(report, func(r *Observation) {
		second := proto.Clone(r.Resources[0]).(*agentv1.ResourceObservation)
		second.ResourceId = (work.ID{99}).String()
		r.Resources = append(r.Resources, second)
	})
}

func workloadSeed() *Observation {
	applied := runtime.AppliedResource{Generation: fuzzResource.Generation, RevisionID: work.ID{4},
		WorkDigest: work.Digest{5}, OperationID: work.ID{6}, Step: 1, RestartOrdinal: 2}
	report := RuntimeObservation(runtime.ResourceRef(fuzzResource), runtime.Observation{
		Ready: true, RevisionID: applied.RevisionID, ObservedAt: fuzzNow, Conditions: []work.ResourceCondition{work.ResourceReady},
		Docker: []runtime.DockerReplica{{Resource: runtime.ResourceRef(fuzzResource), RevisionID: applied.RevisionID,
			RestartOrdinal: applied.RestartOrdinal, ImageDigest: work.Digest{7}, Running: true,
			Uplink: netip.MustParseAddrPort("10.2.0.1:33000")}},
	}, applied)
	report.Sequence = 3
	report.ReportProof = &workcodec.ReportProof{AgentId: (work.ID{8}).String(), SessionId: (work.ID{9}).String(),
		ReportSequence: report.Sequence, JournalCounter: 2}
	return report
}

func resourceSeeds() []*Observation {
	base := resourceObservationFixture(fuzzNow)
	route := mutated(base, func(r *Observation) {
		item := r.Resources[0]
		item.RouteGeneration, item.RevisionId = new(item.ResourceGeneration), ""
	})
	return []*Observation{
		base, route, servedRouteFixture(fuzzNow, servedLeaf()),
		withSecondResource(base),
		mutated(base, func(r *Observation) { r.ObservedAt = workcodec.Timestamp(fuzzNow.Add(time.Hour)) }),
		mutated(base, func(r *Observation) { r.ReportProof.JournalCounter = math.MaxInt64 + 1 }),
	}
}

func inventorySeeds() []*Observation {
	hello := &Hello{AgentId: (work.ID{8}).String(), TargetId: (work.ID{2}).String(), EnrollmentGeneration: 1, TrustGeneration: 1}
	build := func(nodes []runtime.KubernetesNode) *Observation {
		report := InventoryObservation(hello, fuzzNow, nodes)
		report.Sequence, report.ObservedGeneration = 1, 1
		report.ReportProof = &ReportProof{AgentId: hello.AgentId, ReportSequence: 1}
		return report
	}
	labelled := runtime.KubernetesNode{Name: "node-a.example", Ready: true, Labels: map[string]string{"zone": "a", "arch": "arm64"},
		Taints: []runtime.KubernetesNodeTaint{{Key: "dedicated", Effect: "NoSchedule"}}}
	many := make([]runtime.KubernetesNode, runtime.KubernetesInventoryMaxNodes+1)
	for i := range many {
		many[i] = runtime.KubernetesNode{Name: fmt.Sprintf("node-%03d", i), Ready: true}
	}
	limited := runtime.KubernetesNode{Name: "node-b", Labels: map[string]string{}}
	for i := range inventoryMaxLabels + 1 {
		limited.Labels["label-"+strconv.Itoa(i)] = "v"
	}
	return []*Observation{
		build([]runtime.KubernetesNode{labelled, {Name: "node-b", Unschedulable: true}}),
		build([]runtime.KubernetesNode{limited}),
		build(many[:runtime.KubernetesInventoryMaxNodes]),
		build(many),
		build([]runtime.KubernetesNode{{Name: "Node_A"}}),
	}
}

func FuzzParseWorkloadEvidence(f *testing.F) {
	seed := workloadSeed()
	addObservationSeeds(f, seed,
		withSecondResource(seed),
		mutated(seed, func(r *Observation) { r.ObservedAt = workcodec.Timestamp(fuzzNow.Add(-time.Minute)) }),
		mutated(seed, func(r *Observation) { r.Resources[0].PrivateUplink = "10.2.0.1:33000" }),
	)
	f.Fuzz(func(t *testing.T, raw []byte) {
		report, got, ok := fuzzParse(t, raw, ParseWorkloadEvidence, ErrFrame)
		if ok {
			checkWorkloadEvidence(t, report, got)
			if got.ObservedAt.Before(fuzzNow.Add(-30*time.Second)) || got.ObservedAt.After(fuzzNow.Add(5*time.Second)) {
				t.Fatalf("observed at %v accepted at %v", got.ObservedAt, fuzzNow)
			}
		}
	})
}

// checkRestatedIDs wants each parsed ID to repeat the wire string and not be the zero ID.
func checkRestatedIDs(t *testing.T, ids map[string][2]string) {
	t.Helper()
	for name, pair := range ids {
		if pair[0] != pair[1] || pair[0] == (work.ID{}).String() {
			t.Fatalf("%s id %q does not restate %q or is zero", name, pair[0], pair[1])
		}
	}
}

func checkWorkloadEvidence(t *testing.T, report *Observation, got runtime.WorkloadEvidence) {
	t.Helper()
	proof := report.GetReportProof()
	if report.KubernetesInventory != nil || len(report.Resources) != 1 || proof == nil {
		t.Fatalf("accepted a report that is not one resource with a proof: %+v", report)
	}
	item := report.Resources[0]
	checkRestatedIDs(t, map[string][2]string{
		"agent": {got.Agent.String(), proof.AgentId}, "session": {got.Session.String(), proof.SessionId},
		"operation": {got.Operation.String(), item.AppliedOperationId}, "resource": {got.Resource.String(), item.ResourceId},
		"revision": {got.Revision.String(), item.RevisionId},
	})
	if got.Generation == 0 || uint64(got.Generation) > math.MaxInt64 || uint64(got.Generation) != report.ObservedGeneration ||
		uint64(got.Generation) != item.ResourceGeneration {
		t.Fatalf("generation %d against report %d and item %d", got.Generation, report.ObservedGeneration, item.ResourceGeneration)
	}
	if got.Sequence == 0 || got.Sequence > math.MaxInt64 || got.Sequence != report.Sequence || got.Sequence != proof.ReportSequence ||
		got.Counter == 0 || got.Counter > math.MaxInt64 || got.Counter != proof.JournalCounter {
		t.Fatalf("sequence %d counter %d out of range or unbound", got.Sequence, got.Counter)
	}
	if item.AppliedStep == nil || uint32(got.Step) != *item.AppliedStep || *item.AppliedStep > math.MaxInt32 ||
		got.RestartOrdinal > math.MaxInt64 {
		t.Fatalf("step %d ordinal %d out of range", got.Step, got.RestartOrdinal)
	}
	if got.Ready != item.Ready || (got.Ready && (!item.DataReachable || item.GetOomKilled())) ||
		!bytes.Equal(got.WorkDigest[:], item.AppliedWorkDigest) || !bytes.Equal(got.ImageDigest[:], item.ImageDigest) ||
		got.WorkDigest == (work.Digest{}) || got.ImageDigest == (work.Digest{}) {
		t.Fatalf("readiness or digests do not restate the report: %+v", got)
	}
	for _, bad := range []agentv1.ResourceCondition{agentv1.ResourceCondition_RESOURCE_CONDITION_MISSING,
		agentv1.ResourceCondition_RESOURCE_CONDITION_ISOLATION_DEGRADED} {
		if slices.Contains(item.Conditions, bad) {
			t.Fatalf("accepted a report with condition %v", bad)
		}
	}
	if !got.ObservedAt.Equal(report.ObservedAt.AsTime()) {
		t.Fatalf("observed at %v, report says %v", got.ObservedAt, report.ObservedAt.AsTime())
	}
	switch {
	case item.PrivateUplink == "":
		if got.Uplink.IsValid() {
			t.Fatalf("uplink %v without one reported", got.Uplink)
		}
	case !got.Uplink.IsValid() || got.Uplink.String() != item.PrivateUplink || got.Connector:
		t.Fatalf("uplink %v does not restate %q (connector %v)", got.Uplink, item.PrivateUplink, got.Connector)
	}
}

func FuzzParseInventory(f *testing.F) {
	addObservationSeeds(f, inventorySeeds()...)
	f.Fuzz(func(t *testing.T, raw []byte) {
		report, got, ok := fuzzParse(t, raw, ParseInventory, ErrFrame, ErrInventoryTime)
		if ok {
			checkInventory(t, report, got)
		}
	})
}

func checkInventory(t *testing.T, report *Observation, got runtime.KubernetesInventory) {
	t.Helper()
	snapshot, proof := report.KubernetesInventory, report.ReportProof
	if snapshot == nil || proof == nil || len(report.Resources) != 0 || len(report.Capabilities) != 0 {
		t.Fatalf("accepted a report that is not a bare inventory: %+v", report)
	}
	if got.Target.String() != snapshot.TargetId || got.Agent.String() != proof.AgentId ||
		got.Target == (work.ID{}) || got.Agent == (work.ID{}) {
		t.Fatalf("target %v agent %v do not restate the report", got.Target, got.Agent)
	}
	if got.Generation < 1 || uint64(got.Generation) != report.Sequence || report.Sequence != report.ObservedGeneration ||
		report.Sequence != proof.ReportSequence || got.Enrollment < 1 || uint64(got.Enrollment) != snapshot.EnrollmentGeneration ||
		got.Trust < 1 || uint64(got.Trust) != snapshot.TrustGeneration {
		t.Fatalf("generations %d/%d/%d out of range or unbound", got.Enrollment, got.Trust, got.Generation)
	}
	if got.ObservedAt.After(fuzzNow.Add(10*time.Second)) || fuzzNow.Sub(got.ObservedAt) > runtime.KubernetesInventoryMaxAge {
		t.Fatalf("observed at %v accepted at %v", got.ObservedAt, fuzzNow)
	}
	if len(got.Nodes) > runtime.KubernetesInventoryMaxNodes || len(got.Nodes) != len(snapshot.Nodes) {
		t.Fatalf("%d nodes accepted from %d", len(got.Nodes), len(snapshot.Nodes))
	}
	names := map[string]bool{}
	for i, node := range got.Nodes {
		row := snapshot.Nodes[i]
		if names[node.Name] || node.Name != row.Name || len(node.Name) > 253 || !fuzzDNSName.MatchString(node.Name) {
			t.Fatalf("node name %q repeated, changed or not a lowercase DNS name", node.Name)
		}
		names[node.Name] = true
		checkInventoryNode(t, node, row)
	}
}

func checkInventoryNode(t *testing.T, node runtime.KubernetesNode, row *agentv1.KubernetesNode) {
	t.Helper()
	if len(row.Labels) > inventoryMaxLabels {
		if !node.InventoryLimited || node.Labels != nil || node.Taints != nil {
			t.Fatalf("node %q over the label limit keeps data: %+v", node.Name, node)
		}
		return
	}
	if node.InventoryLimited || len(node.Labels) != len(row.Labels) || len(node.Taints) != len(row.Taints) ||
		len(node.Taints) > 64 || node.Ready != row.Ready || node.Unschedulable != row.Unschedulable {
		t.Fatalf("node %q does not restate its row: %+v", node.Name, node)
	}
	for key, value := range node.Labels {
		if !fuzzText(key, 317) || key == "" || !fuzzText(value, 128) {
			t.Fatalf("node %q label %q=%q breaks the text bounds", node.Name, key, value)
		}
	}
	for _, taint := range node.Taints {
		if taint.Key == "" || !fuzzText(taint.Key, 317) ||
			!slices.Contains([]string{"NoSchedule", "NoExecute", "PreferNoSchedule"}, taint.Effect) {
			t.Fatalf("node %q taint %+v is out of range", node.Name, taint)
		}
	}
}

func fuzzText(value string, limit int) bool {
	return len(value) <= limit && utf8.ValidString(value) && !slices.ContainsFunc([]rune(value), unicode.IsControl)
}

func FuzzParseResourceObservation(f *testing.F) {
	addObservationSeeds(f, resourceSeeds()...)
	f.Fuzz(func(t *testing.T, raw []byte) {
		report, got, ok := fuzzParse(t, raw, ParseResourceObservation, ErrFrame, ErrReportTime)
		if ok {
			checkResourceReport(t, report, got)
		}
	})
}

func checkResourceReport(t *testing.T, report *Observation, got runtime.ResourceReport) {
	t.Helper()
	proof := report.ReportProof
	if report.KubernetesInventory != nil || len(report.Resources) != 1 || len(report.Capabilities) != 0 || proof == nil {
		t.Fatalf("accepted a report that is not one resource: %+v", report)
	}
	item := report.Resources[0]
	if got.ObservedAt.After(fuzzNow.Add(10*time.Second)) || fuzzNow.Sub(got.ObservedAt) > runtime.KubernetesInventoryMaxAge {
		t.Fatalf("observed at %v accepted at %v", got.ObservedAt, fuzzNow)
	}
	if got.Generation == 0 || uint64(got.Generation) > math.MaxInt64 || uint64(got.Generation) != item.ResourceGeneration ||
		item.ResourceGeneration != report.ObservedGeneration || got.Sequence == 0 || got.Sequence > math.MaxInt64 ||
		got.Sequence != report.Sequence || got.Sequence != proof.ReportSequence || got.Counter > math.MaxInt64 ||
		got.Counter != proof.JournalCounter {
		t.Fatalf("generation %d sequence %d counter %d out of range or unbound", got.Generation, got.Sequence, got.Counter)
	}
	checkRestatedIDs(t, map[string][2]string{"agent": {got.Agent.String(), proof.AgentId},
		"session": {got.Session.String(), proof.SessionId}, "resource": {got.Resource.String(), item.ResourceId}})
	if (got.Revision == (work.ID{})) != (item.RevisionId == "") || (got.Revision != (work.ID{}) && got.Revision.String() != item.RevisionId) {
		t.Fatalf("revision %v does not restate %q", got.Revision, item.RevisionId)
	}
	if got.Counter == 0 && got.Route != nil {
		t.Fatalf("a report without journal work carries applied route %+v", got.Route)
	}
	checkRouteReport(t, item, got)
}

func checkRouteReport(t *testing.T, item *agentv1.ResourceObservation, got runtime.ResourceReport) {
	t.Helper()
	if got.Route != nil {
		route := got.Route
		if item.RouteGeneration == nil || *item.RouteGeneration != item.ResourceGeneration || item.RevisionId != "" ||
			item.AppliedStep == nil || uint32(route.Step) != *item.AppliedStep || *item.AppliedStep > math.MaxInt32 ||
			route.Generation != got.Generation || route.OperationID.String() != item.AppliedOperationId ||
			route.OperationID == (work.ID{}) || route.WorkDigest == (work.Digest{}) ||
			!bytes.Equal(route.WorkDigest[:], item.AppliedWorkDigest) {
			t.Fatalf("applied route %+v is not bound to the report", route)
		}
	}
	if got.RouteReady && (item.RouteGeneration == nil || item.PublicReadyAt == nil) {
		t.Fatalf("route ready without a route probe")
	}
	checkRouteTransition(t, item, got.RouteTransition)
	checkServingCertificate(t, item, got.Certificate)
}

func checkRouteTransition(t *testing.T, item *agentv1.ResourceObservation, transition *runtime.RouteTransitionReport) {
	t.Helper()
	if transition != nil {
		evidence := item.GetRouteTransitionEvidence()
		if evidence == nil || item.RouteGeneration == nil || evidence.GetRouteId() != item.ResourceId ||
			evidence.GetRouteGeneration() != *item.RouteGeneration || transition.Digest == (work.Digest{}) ||
			transition.Hostname != evidence.GetHostname() {
			t.Fatalf("route transition %+v is not bound to its evidence", transition)
		}
		configured := map[string]bool{}
		for _, backend := range evidence.GetBackends() {
			configured[net.JoinHostPort(backend.GetPrivateAddress(), strconv.FormatUint(uint64(backend.GetPort()), 10))] = true
		}
		for _, endpoint := range item.GetReadyEdgeBackends() {
			if !configured[endpoint] {
				t.Fatalf("ready endpoint %q is not in the signed route", endpoint)
			}
		}
	}
}

func checkServingCertificate(t *testing.T, item *agentv1.ResourceObservation, served *runtime.ServingCertificate) {
	t.Helper()
	if served != nil {
		leaf := item.GetServingCertificate()
		if item.RouteGeneration == nil || leaf == nil || served.LeafSHA256 == (work.Digest{}) ||
			!bytes.Equal(served.LeafSHA256[:], leaf.GetLeafSha256()) || !validate.ApplicationHostname(string(served.ServerName)) ||
			string(served.ServerName) != leaf.GetServerName() || !served.NotAfter.Equal(leaf.GetNotAfter().AsTime()) {
			t.Fatalf("serving certificate %+v is not the verified leaf of a route report", served)
		}
	}
}

func signedWorkloadPair(report *Observation, key ed25519.PrivateKey) ([]byte, []byte) {
	preimage, err := SigningInput(report)
	if err != nil {
		panic(err)
	}
	return preimage, ed25519.Sign(key, preimage)
}

func FuzzDecodeWorkloadEvidence(f *testing.F) {
	private := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	public := private.Public().(ed25519.PublicKey)
	seed := workloadSeed()
	preimage, signature := signedWorkloadPair(seed, private)
	f.Add(preimage, signature)
	f.Add(preimage, signature[:len(signature)-1])
	f.Add(preimage[:len(preimage)-1], signature)
	other, otherSignature := signedWorkloadPair(mutated(seed, func(r *Observation) { r.Sequence++ }), private)
	f.Add(other, signature)
	f.Add(preimage, otherSignature)
	f.Add([]byte(nil), []byte(nil))
	f.Fuzz(func(t *testing.T, preimage, signature []byte) {
		got, err := DecodeWorkloadEvidence(preimage, signature, public)
		again, errAgain := DecodeWorkloadEvidence(preimage, signature, public)
		if !errors.Is(err, errAgain) || !reflect.DeepEqual(got, again) {
			t.Fatalf("not deterministic: (%+v, %v) then (%+v, %v)", got, err, again, errAgain)
		}
		if err != nil {
			if !errors.Is(err, ErrFrame) {
				t.Fatalf("undocumented error %T: %v", err, err)
			}
			return
		}
		if !ed25519.Verify(public, preimage, signature) {
			t.Fatalf("accepted a report the node key did not sign")
		}
		if got.Digest != sha256.Sum256(preimage) {
			t.Fatalf("digest %x is not the digest of the signed preimage", got.Digest)
		}
		body, ok := bytes.CutPrefix(preimage, []byte("codename.agent.v1/observation/1\x00"))
		report := new(Observation)
		if !ok || Decode(body, report) != nil {
			t.Fatalf("accepted a preimage that is not a canonical observation")
		}
		report.GetReportProof().Signature = signature
		checkWorkloadEvidence(t, report, got)
	})
}

func routeWorkSeeds(f *testing.F) {
	f.Helper()
	backend := func(n byte, bound bool) runtime.RouteWorkBackend {
		item := runtime.RouteWorkBackend{Server: work.ID{n}, Address: netip.MustParseAddrPort(fmt.Sprintf("10.2.0.%d:8080", n))}
		if bound {
			item.Revision, item.Placement, item.Target = work.ID{n, 1}, work.ID{n, 2}, work.ID{n, 3}
		}
		return item
	}
	base := runtime.RouteWorkInput{Route: fuzzResource.ID, Group: work.ID{4}, Host: "app.example.test", Profile: "edge"}
	for _, input := range []runtime.RouteWorkInput{
		{Route: base.Route, Group: base.Group, Host: base.Host, Profile: "edge", Remove: true},
		{Route: base.Route, Group: base.Group, Host: base.Host, Profile: "tunnel", Backends: []runtime.RouteWorkBackend{backend(1, false)}},
		{Route: base.Route, Group: base.Group, Host: base.Host, Profile: "edge", Backends: []runtime.RouteWorkBackend{backend(1, true), backend(2, true)},
			ExpectedTransition: work.Digest{9}},
		{Route: base.Route, Group: base.Group, Host: base.Host, Profile: "edge", Backends: []runtime.RouteWorkBackend{backend(1, true), backend(2, false)}},
	} {
		data, err := EncodeRouteWork(input)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(nil))
	f.Add(bytes.Repeat([]byte{0xff}, 1<<15))
}

func FuzzDecodeEdgeRoute(f *testing.F) {
	routeWorkSeeds(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		input := new(WorkInput)
		if Decode(raw, input) != nil {
			return
		}
		action, err := DecodeEdgeRoute(input, fuzzResource)
		again, errAgain := DecodeEdgeRoute(input, fuzzResource)
		if !errors.Is(err, errAgain) || !reflect.DeepEqual(action, again) {
			t.Fatalf("not deterministic: (%+v, %v) then (%+v, %v)", action, err, again, errAgain)
		}
		if err != nil {
			if !errors.Is(err, workcodec.ErrWorkDenied) || !reflect.DeepEqual(action, work.EdgeRouteAction{}) {
				t.Fatalf("rejection %T %v with result %+v", err, err, action)
			}
			return
		}
		checkEdgeRoute(t, input.GetApplyRoute(), action)
	})
}

func checkEdgeRoute(t *testing.T, route *agentv1.ApplyRoute, action work.EdgeRouteAction) {
	t.Helper()
	intent := action.Intent
	// The decoder applies the DNS name rule; the edge executor adds ApplicationHostname.
	host, err := validate.DNSName(string(intent.Hostname))
	if intent.Resource != fuzzResource || err != nil || host != string(intent.Hostname) || host != route.Host {
		t.Fatalf("host %q reached the edge without passing the DNS name rule", intent.Hostname)
	}
	if action.Remove != (len(intent.Backends) == 0) || len(intent.Backends) > 32 || len(intent.Backends) != len(route.Backends) ||
		!slices.Contains([]string{"edge", "tunnel"}, action.Profile) {
		t.Fatalf("action %+v does not follow the route shape", action)
	}
	for _, backend := range intent.Backends {
		ip, err := netip.ParseAddr(backend.Host)
		if err != nil || ip.String() != backend.Host || !validate.PrivateBackendIP(ip) || backend.Port == 0 {
			t.Fatalf("backend %+v reached the edge unvalidated", backend)
		}
	}
	if (action.ExpectedTransition != work.Digest{}) && intent.Group == (work.ID{}) {
		t.Fatalf("expected transition %x on an unbound route", action.ExpectedTransition)
	}
}
