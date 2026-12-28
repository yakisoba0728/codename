package docker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
)

func httpReadinessPlacement(path string) runtime.ResolvedPlacement {
	in := testPlacement()
	in.Docker.Readiness = runtime.BackendHealth{Kind: runtime.ProbeHTTP, Path: path, Port: in.Docker.Port,
		SuccessMin: 200, SuccessMax: 399, Interval: 10 * time.Second, Timeout: 3 * time.Second}
	return in
}

func healthyContainer(t *testing.T, in runtime.ResolvedPlacement) container.InspectResponse {
	t.Helper()
	var item container.InspectResponse
	step := inspectFixture(in, "current", "running", containerLabels(in))
	if err := json.Unmarshal([]byte(step.body), &item); err != nil {
		t.Fatal(err)
	}
	item.State.Health = &container.Health{Status: container.Healthy}
	return item
}

func firstDeploymentExecutor(t *testing.T, in runtime.ResolvedPlacement) *Executor {
	t.Helper()
	item := healthyContainer(t, in)
	create := mutate("POST", "/containers/create", `{"Id":"current"}`)
	create.check = func(req *http.Request) {
		var config container.Config
		if err := json.NewDecoder(req.Body).Decode(&config); err != nil || config.Labels[readinessLabel] != encode(in.Docker.Readiness) {
			t.Fatalf("missing signed readiness on new container: %v", err)
		}
	}
	empty := get("/containers/json", "[]")
	running := get("/containers/current/json", encode(item))
	e := fakeExecutor(t, engineVersion(), empty, empty, networkList(in), inspectNetworkFixture(in, true),
		inspectedImage(imageReference(in)), create, inspectFixture(in, item.ID, "created", containerLabels(in)),
		mutate("POST", "/containers/current/start", ""), running,
		containerList(in, item.ID), running, networkList(in), inspectNetworkFixture(in, true))
	if e.privateHTTP == nil {
		t.Fatal("default executor has no HTTP transport")
	}
	return e
}

func TestDockerHTTPReadinessObservation(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		status     int
		err        error
		ready      bool
	}{
		{"root", "/", 200, nil, true},
		{"redirect", "/ready/", 399, nil, true},
		{"informational", "/ready", 199, nil, false},
		{"bad request", "/", 400, nil, false},
		{"missing", "/ready", 404, nil, false},
		{"unavailable", "/ready", 503, nil, false},
		{"transport failure", "/", 200, errors.New("connection failed"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := httpReadinessPlacement(tc.path)
			e := firstDeploymentExecutor(t, in)
			calls := 0
			e.privateHTTP = func(ctx context.Context, endpoint netip.AddrPort, path string) (int, error) {
				calls++
				if endpoint != netip.MustParseAddrPort("172.19.0.2:8080") || path != tc.path {
					t.Fatalf("unexpected readiness request to %s%s", endpoint, path)
				}
				if until, ok := ctx.Deadline(); !ok || time.Until(until) > in.Docker.Readiness.Timeout {
					t.Fatal("missing readiness deadline")
				}
				return tc.status, tc.err
			}
			assertApply(t, e, in, runtime.OutcomeObserved, nil)
			seen, err := e.Observe(t.Context(), in.Target, in.Resource)
			if err != nil || calls != 1 || seen.Ready != tc.ready || slices.Contains(seen.Conditions, work.ResourceServing) != tc.ready {
				t.Fatalf("observation %+v, calls %d, error %v", seen, calls, err)
			}
		})
	}
}

func TestDockerHTTPReadinessRestartRetriesOnTimeoutAnd404(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		in := httpReadinessPlacement("/ready")
		in.RestartOrdinal = 1
		item := healthyContainer(t, in)
		var steps []exchange
		for range 3 {
			steps = append(steps, get("/containers/current/json", encode(item)), networkList(in), inspectNetworkFixture(in, true))
		}
		e := fakeExecutor(t, steps...)
		start := time.Now()
		calls := 0
		e.privateHTTP = func(ctx context.Context, endpoint netip.AddrPort, path string) (int, error) {
			if elapsed := time.Since(start); elapsed != time.Duration(calls)*in.Docker.Readiness.Interval ||
				endpoint != netip.MustParseAddrPort("172.19.0.2:8080") || path != "/ready" {
				t.Fatalf("unexpected readiness request at %v to %s%s", elapsed, endpoint, path)
			}
			calls++
			switch calls {
			case 1:
				<-ctx.Done()
				return 200, nil
			case 2:
				return 404, nil
			default:
				return 204, nil
			}
		}
		if err := e.waitReady(t.Context(), in, item.ID, "network-id", item.Image); err != nil || calls != 3 {
			t.Fatalf("restart probes %d, error %v", calls, err)
		}
	})
}

func TestDockerHTTPReadinessRejectsDrift(t *testing.T) {
	in := httpReadinessPlacement("/ready")
	other := httpReadinessPlacement("/other")
	weak, otherPort := in.Docker.Readiness, in.Docker.Readiness
	weak.SuccessMax = 499
	otherPort.Port = 9090
	for name, value := range map[string]string{
		"invalid": "{", "missing path": "{}", "null": "null", "weak status": encode(weak),
		"other port":    encode(otherPort),
		"unknown field": `{"unexpected":true,` + readinessValue(in.Docker.Readiness)[1:],
	} {
		t.Run(name, func(t *testing.T) {
			item := healthyContainer(t, in)
			item.Config.Labels[readinessLabel] = value
			replica, err := observedReplica(in.Resource.ID, item)
			if err != nil {
				t.Fatal(err)
			}
			if matchesContainer(item, in, "network-id", item.Image) || fakeExecutor(t).replicaReady(t.Context(), item, replica, nil) {
				t.Fatal("accepted a different or invalid readiness label")
			}
		})
	}
	item := healthyContainer(t, in)
	if matchesContainer(item, other, "network-id", item.Image) || matchesContainer(item, testPlacement(), "network-id", item.Image) {
		t.Fatal("reused a container with a different readiness path")
	}
	delete(item.Config.Labels, readinessLabel)
	if matchesContainer(item, in, "network-id", item.Image) {
		t.Fatal("reused a container missing its signed readiness path")
	}
}

func TestDockerReadinessWithoutAnExplicitPath(t *testing.T) {
	in := testPlacement()
	item := healthyContainer(t, in)
	replica, err := observedReplica(in.Resource.ID, item)
	if err != nil {
		t.Fatal(err)
	}
	if _, declared := item.Config.Labels[readinessLabel]; declared || !fakeExecutor(t).replicaReady(t.Context(), item, replica, nil) {
		t.Fatal("implicit readiness must still use the image health check on a plain node")
	}
	cmd := uplinkProbeCommand(netip.MustParseAddrPort("172.19.0.2:8080"), in.Docker.Readiness)
	if !slices.Equal(cmd, []string{uplinkBinary, "runtime-probe", "172.19.0.2:8080", "/", "200", "499"}) {
		t.Fatalf("implicit relay probe changed: %q", cmd)
	}
}

func TestDockerHTTPReadinessRequiresPrivateOwnedNetwork(t *testing.T) {
	in := httpReadinessPlacement("/")
	for _, tc := range []struct {
		name, address, network string
		isolated               bool
	}{
		{"public IP", "192.0.2.9", "network-id", true},
		{"loopback", "127.0.0.1", "network-id", true},
		{"wrong bridge", "172.19.0.2", "foreign", true},
		{"lost isolation", "172.19.0.2", "network-id", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := healthyContainer(t, in)
			network := item.NetworkSettings.Networks[networkName(in)]
			network.NetworkID, network.IPAddress = tc.network, netip.MustParseAddr(tc.address)
			replica, err := observedReplica(in.Resource.ID, item)
			if err != nil {
				t.Fatal(err)
			}
			e := fakeExecutor(t, networkList(in), inspectNetworkFixture(in, tc.isolated))
			e.privateHTTP = func(context.Context, netip.AddrPort, string) (int, error) {
				t.Fatal("contacted an unapproved destination")
				return 0, nil
			}
			if e.replicaReady(t.Context(), item, replica, nil) {
				t.Fatal("image HEALTHCHECK masked an invalid destination")
			}
		})
	}
}

func TestDockerHTTPReadinessUsesUplinkWithoutFallback(t *testing.T) {
	in := httpReadinessPlacement("/ready/")
	item := healthyContainer(t, in)
	replica, err := observedReplica(in.Resource.ID, item)
	if err != nil {
		t.Fatal(err)
	}
	labels := uplinkLabels(item.Config.Labels)
	labels[uplinkContainerLabel] = item.ID
	name := item.Name + "-uplink"
	list := get("/containers/json", encode([]map[string]any{{"Id": "relay", "Names": []string{name}}}))
	relay := func(state *container.State) exchange {
		return get("/containers/relay/json", encode(map[string]any{
			"Id": "relay", "Name": name, "Config": map[string]any{"Labels": labels}, "State": state,
			"NetworkSettings": map[string]any{"Ports": map[string]any{
				"18090/tcp": []map[string]string{{"HostIp": "10.0.0.8", "HostPort": "32123"}},
			}},
		}))
	}
	create := exchange{method: "POST", path: "/containers/relay/exec", status: http.StatusInternalServerError}
	create.check = func(req *http.Request) {
		var command struct{ Cmd []string }
		want := []string{uplinkBinary, "runtime-probe", "172.19.0.2:8080", "/ready/", "200", "399"}
		if err := json.NewDecoder(req.Body).Decode(&command); err != nil || !slices.Equal(command.Cmd, want) {
			t.Fatalf("relay command %q, error %v", command.Cmd, err)
		}
	}
	e := fakeExecutor(t, list, relay(item.State), create)
	e.uplink = &UplinkOptions{Address: netip.MustParseAddr("10.0.0.8")}
	e.readiness = func(context.Context, runtime.DockerReplica) (runtime.PublicProbe, error) {
		t.Fatal("pathless callback replaced the signed probe")
		return runtime.PublicProbe{}, nil
	}
	if e.replicaReady(t.Context(), item, replica, nil) {
		t.Fatal("reported ready after the relay failed to run the signed probe")
	}

	// Observation must probe the very relay it just inspected. Looking up the
	// name again could run the probe in a replacement with a different port.
	paused := *item.State
	paused.Paused = true
	for _, tc := range []struct {
		name  string
		steps []exchange
		port  uint16
	}{
		{"published", []exchange{list, relay(item.State), create}, 32123},
		{"paused", []exchange{list, relay(&paused)}, 0},
		{"missing", []exchange{get("/containers/json", "[]")}, 0},
	} {
		executor := fakeExecutor(t, tc.steps...)
		executor.uplink, executor.readiness = e.uplink, e.readiness
		applied := runtime.AppliedResource{Generation: in.Resource.Generation, RevisionID: in.RevisionID}
		seen, err := executor.observeReplicas(t.Context(), in.Target, in.Resource.ID, applied, []container.InspectResponse{item})
		if err != nil || seen.Ready || len(seen.Docker) != 1 || seen.Docker[0].Uplink.Port() != tc.port {
			t.Fatalf("%s relay observation = %+v, err = %v", tc.name, seen, err)
		}
	}
}
