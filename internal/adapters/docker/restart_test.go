package docker

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
)

func TestRestartOrdinalChangesSpecDigest(t *testing.T) {
	input := runtime.ResolvedPlacement{Resource: work.ResourceRef{ID: work.ID{1}}, RevisionID: work.ID{2},
		ImageDigest: work.Digest{3}, Docker: &runtime.DockerPlacement{Repository: "example.test/app", Port: 8080}}
	original := specDigest(input)
	for i := uint64(1); i <= 2; i++ {
		input.RestartOrdinal = i
		if specDigest(input) == original {
			t.Fatalf("순번 %d가 스펙 digest에 반영되지 않음", i)
		}
		if got := containerLabels(input)[instanceLabel]; got != strconv.FormatUint(i, 10) {
			t.Fatalf("인스턴스 라벨 = %q", got)
		}
	}
}

func TestSameOrdinalConvergesAndNextOrdinalReplaces(t *testing.T) {
	input := testPlacement()
	input.RestartOrdinal = 1
	input.Docker.Readiness.Interval = time.Millisecond
	observed := runtime.AppliedResource{RevisionID: input.RevisionID, RestartOrdinal: 1}
	item := inspectFixture(input, "current", "running", containerLabels(input))
	// Re-selecting this revision advances the release but reuses its instance.
	input.Resource.Generation++
	input.Resource.Fence++
	e := fakeExecutor(t, containerList(input, "current"), item, networkList(input), inspectNetworkFixture(input, true),
		inspectedImage(imageReference(input)), item, item)
	e.readiness = func(_ context.Context, item runtime.DockerReplica) (runtime.PublicProbe, error) {
		return runtime.PublicProbe{Revision: item.RevisionID, StatusCode: 200, TLSValid: true,
			Connectivity: runtime.Connectivity{Reachable: true}}, nil
	}
	if err := e.ensureRevision(t.Context(), input, observed, secretvalue.Value{}, nil); err != nil {
		t.Fatal(err)
	}

	input.RestartOrdinal++
	item = inspectFixture(input, "replacement", "running", containerLabels(input))
	replacement := fakeExecutor(t, get("/containers/json", "[]"), networkList(input), inspectNetworkFixture(input, true),
		inspectedImage(imageReference(input)), mutate("POST", "/containers/create", `{"Id":"replacement"}`),
		inspectFixture(input, "replacement", "created", containerLabels(input)),
		mutate("POST", "/containers/replacement/start", ""), item, item, item)
	calls := 0
	replacement.readiness = func(ctx context.Context, item runtime.DockerReplica) (runtime.PublicProbe, error) {
		calls++
		if calls == 1 {
			return runtime.PublicProbe{StatusCode: 503}, nil
		}
		return e.readiness(ctx, item)
	}
	if err := replacement.ensureRevision(t.Context(), input, observed, secretvalue.Value{}, nil); err != nil || calls != 2 {
		t.Fatalf("교체 준비 검사 결과: %v, 탐침 %d회", err, calls)
	}
}

func TestStatefulRestartRestoresRunningInstanceOnStartFailure(t *testing.T) {
	old := testPlacement()
	old.Docker.Availability = "stateful"
	input := old
	input.RestartOrdinal = 1
	observed := runtime.AppliedResource{RevisionID: old.RevisionID}
	oldRunning := inspectFixture(old, "prior", "running", containerLabels(old))
	e := fakeExecutor(t, get("/containers/json", "[]"), networkList(input), inspectNetworkFixture(input, true),
		containerList(old, "prior"), oldRunning, inspectedImage(imageReference(input)),
		mutate("POST", "/containers/create", `{"Id":"failed"}`), inspectFixture(input, "failed", "created", containerLabels(input)),
		mutate("POST", "/containers/prior/stop", ""), inspectFixture(old, "prior", "exited", containerLabels(old)),
		exchange{method: "POST", path: "/containers/failed/start", status: 500},
		mutate("POST", "/containers/failed/stop", ""), inspectFixture(input, "failed", "exited", containerLabels(input)),
		mutate("DELETE", "/containers/failed", ""), mutate("POST", "/containers/prior/start", ""), oldRunning)
	if err := e.ensureRevision(t.Context(), input, observed, secretvalue.Value{}, nil); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("기존 인스턴스 복구 후 결과: %v", err)
	}
}

func TestRestartSortsAppliedInstanceFirst(t *testing.T) {
	revision := work.ID{3}
	items := []runtime.DockerReplica{
		{RevisionID: work.ID{4}},
		{RevisionID: revision, RestartOrdinal: 1},
		{RevisionID: revision, RestartOrdinal: 2},
		{RevisionID: revision},
	}
	sortReplicas(items, runtime.AppliedResource{RevisionID: revision, RestartOrdinal: 2})
	if items[0].RestartOrdinal != 2 || items[1].RestartOrdinal != 0 || items[2].RestartOrdinal != 1 ||
		items[3].RevisionID != (work.ID{4}) {
		t.Fatalf("적용 인스턴스 우선 순서: %+v", items)
	}
}

func TestRestartProbeUsesContainerHealthWithoutUplink(t *testing.T) {
	e := fakeExecutor(t)
	item := container.InspectResponse{State: &container.State{Running: true}}
	replica := runtime.DockerReplica{Address: "10.0.0.2", Port: 8080}
	if e.probeRevision(t.Context(), item, replica, runtime.BackendHealth{}, nil) {
		t.Fatal("container without readiness evidence was accepted")
	}
	item.State.Health = &container.Health{Status: container.Healthy}
	if !e.probeRevision(t.Context(), item, replica, runtime.BackendHealth{}, nil) {
		t.Fatal("healthy container was rejected")
	}
}

func TestEnsureRejectsOlderOrdinalBeforeTouchingContainers(t *testing.T) {
	input := testPlacement()
	input.Docker.Availability = "stateful"
	applied := runtime.AppliedResource{RevisionID: input.RevisionID, RestartOrdinal: 3}
	e := fakeExecutor(t)
	for _, ordinal := range []uint64{0, 2} {
		input.RestartOrdinal = ordinal
		if err := e.ensureRevision(t.Context(), input, applied, secretvalue.Value{}, nil); !errors.Is(err, errcode.AGENT003) {
			t.Fatalf("적용 순번 3 이후 순번 %d의 결과 = %v", ordinal, err)
		}
	}
}

func TestRestartReadinessHonorsStatusRangeAndTimeout(t *testing.T) {
	in := testPlacement()
	in.RestartOrdinal = 1
	in.Docker.Readiness = runtime.BackendHealth{Kind: runtime.ProbeHTTP, SuccessMin: 201, SuccessMax: 299,
		Timeout: time.Second, Interval: time.Millisecond}
	running := inspectFixture(in, "candidate", "running", containerLabels(in))
	e := fakeExecutor(t, running, running, running)
	status := []int{200, 404, 299}
	e.readiness = func(ctx context.Context, replica runtime.DockerReplica) (runtime.PublicProbe, error) {
		if until, ok := ctx.Deadline(); !ok || time.Until(until) > in.Docker.Readiness.Timeout {
			t.Fatal("개별 준비 탐침에 제한 시간이 적용되지 않음")
		}
		code := status[0]
		status = status[1:]
		return runtime.PublicProbe{Revision: replica.RevisionID, StatusCode: code, TLSValid: true,
			Connectivity: runtime.Connectivity{Reachable: true}}, nil
	}
	if err := e.waitReady(t.Context(), in, "candidate", "network-id", "image-id"); err != nil || len(status) != 0 {
		t.Fatalf("준비 검사 결과 = %v, 남은 응답 = %v", err, status)
	}
}

func TestRestartReadinessRejectsStaleHealthyState(t *testing.T) {
	in := testPlacement()
	in.RestartOrdinal = 1
	for _, status := range []container.ContainerState{container.StatePaused, container.StateRestarting} {
		t.Run(string(status), func(t *testing.T) {
			step := inspectFixture(in, "candidate", "running", containerLabels(in))
			var item container.InspectResponse
			if err := json.Unmarshal([]byte(step.body), &item); err != nil {
				t.Fatal(err)
			}
			item.State.Status = status
			item.State.Paused = status == container.StatePaused
			item.State.Restarting = status == container.StateRestarting
			item.State.Health = &container.Health{Status: container.Healthy}
			step.body = encode(item)
			e := fakeExecutor(t, step)
			if err := e.waitReady(t.Context(), in, "candidate", "network-id", "image-id"); !errors.Is(err, errcode.RUN002) {
				t.Fatalf("이전 상태의 건강 검사 결과를 수락함: %v", err)
			}
		})
	}
}

func TestStatefulRestartReplayKeepsStoppedWriterForRollback(t *testing.T) {
	prior := testPlacement()
	prior.Docker.Availability = "stateful"
	in := prior
	in.RestartOrdinal = 2
	in.Docker.Readiness.Interval = time.Hour
	running := inspectFixture(in, "candidate", "running", containerLabels(in))
	for _, tc := range []struct {
		name        string
		cancelProbe bool
		want        error
	}{
		{"ready", false, nil},
		{"canceled during probe", true, errcode.RUN002},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []exchange{containerList(in, "candidate"), running, networkList(in), inspectNetworkFixture(in, true),
				containerList(prior, "prior"), inspectFixture(prior, "prior", "exited", containerLabels(prior)),
				inspectedImage(imageReference(in)), running, running}
			if tc.cancelProbe {
				steps = append(steps, mutate("POST", "/containers/candidate/stop", ""),
					inspectFixture(in, "candidate", "exited", containerLabels(in)),
					mutate("DELETE", "/containers/candidate", ""), mutate("POST", "/containers/prior/start", ""),
					inspectFixture(prior, "prior", "running", containerLabels(prior)))
			}
			e := fakeExecutor(t, steps...)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			e.readiness = func(_ context.Context, replica runtime.DockerReplica) (runtime.PublicProbe, error) {
				if tc.cancelProbe {
					cancel()
				}
				return runtime.PublicProbe{Revision: replica.RevisionID, StatusCode: 200, TLSValid: true,
					Connectivity: runtime.Connectivity{Reachable: true}}, nil
			}
			applied := runtime.AppliedResource{RevisionID: prior.RevisionID}
			if err := e.ensureRevision(ctx, in, applied, secretvalue.Value{}, nil); !errors.Is(err, tc.want) {
				t.Fatalf("중지 후 재실행 결과 = %v, 기대 = %v", err, tc.want)
			}
		})
	}
}

func TestRestartStopResponseLostRestoresPriorAfterRemovingCandidate(t *testing.T) {
	prior := testPlacement()
	prior.Docker.Availability = "singleton"
	in := prior
	in.RestartOrdinal = 1
	old := inspectFixture(prior, "prior", "running", containerLabels(prior))
	for name, stop := range map[string][]exchange{
		"stop":    {{method: "POST", path: "/containers/prior/stop", status: 500}},
		"inspect": {mutate("POST", "/containers/prior/stop", ""), {method: "GET", path: "/containers/prior/json", status: 500}},
	} {
		t.Run(name, func(t *testing.T) {
			steps := []exchange{get("/containers/json", "[]"), networkList(in), inspectNetworkFixture(in, true),
				containerList(prior, "prior"), old, inspectedImage(imageReference(in)),
				mutate("POST", "/containers/create", `{"Id":"candidate"}`), inspectFixture(in, "candidate", "created", containerLabels(in))}
			steps = append(steps, stop...)
			steps = append(steps, mutate("POST", "/containers/candidate/stop", ""),
				inspectFixture(in, "candidate", "created", containerLabels(in)),
				mutate("DELETE", "/containers/candidate", ""), mutate("POST", "/containers/prior/start", ""), old)
			e := fakeExecutor(t, steps...)
			applied := runtime.AppliedResource{RevisionID: prior.RevisionID}
			if err := e.ensureRevision(t.Context(), in, applied, secretvalue.Value{}, nil); !errors.Is(err, errcode.WORK002) {
				t.Fatalf("중지 결과 불명 시 복구 결과 = %v", err)
			}
		})
	}
}

func TestRestoreRevisionRequiresCandidateRemovalAndRunningWriter(t *testing.T) {
	prior := testPlacement()
	in := prior
	in.RestartOrdinal = 1
	stop := mutate("POST", "/containers/candidate/stop", "")
	stopped := inspectFixture(in, "candidate", "exited", containerLabels(in))
	remove := mutate("DELETE", "/containers/candidate", "")
	start := mutate("POST", "/containers/prior/start", "")
	running := inspectFixture(prior, "prior", "running", containerLabels(prior))
	for _, tc := range []struct {
		name   string
		uplink bool
		want   error
		steps  []exchange
	}{
		{"gone before stop", false, nil, []exchange{
			{method: "POST", path: stop.path, status: 404}, start, running}},
		{"gone after stop", false, nil, []exchange{
			stop, {method: "GET", path: stopped.path, status: 404}, start, running}},
		{"gone on remove", false, nil, []exchange{
			stop, stopped, {method: "DELETE", path: remove.path, status: 404}, start, running}},
		{"remove uncertain", false, errcode.WORK002, []exchange{
			stop, stopped, {method: "DELETE", path: remove.path, status: 500}}},
		{"writer exited", false, errcode.WORK002, []exchange{
			stop, stopped, remove, start, inspectFixture(prior, "prior", "exited", containerLabels(prior))}},
		{"relay cleanup uncertain", true, errcode.WORK002, []exchange{
			{method: "GET", path: "/containers/json", status: 500}, stop, stopped, remove, start, running}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := fakeExecutor(t, tc.steps...)
			if tc.uplink {
				e.uplink = &UplinkOptions{}
			}
			if err := e.restoreRevision(t.Context(), in, "candidate", "prior", nil); !errors.Is(err, tc.want) {
				t.Fatalf("후보 정리와 기존 인스턴스 복구 결과 = %v, 기대 = %v", err, tc.want)
			}
		})
	}
}

func TestRestartRequiresAnExplicitlyInactiveWriter(t *testing.T) {
	in := testPlacement()
	for _, status := range []container.ContainerState{"", container.StateRunning, container.StateRestarting, container.StatePaused} {
		item := healthyContainer(t, in)
		item.State = &container.State{Status: status}
		inspect := get("/containers/current/json", encode(item))
		e := fakeExecutor(t, containerList(in, "current"), inspect, mutate("POST", "/containers/current/stop", ""), inspect)
		if _, err := e.volumeWriter(t.Context(), in, "claim", ""); !errors.Is(err, errcode.WORK002) {
			t.Fatalf("writer with ambiguous state %q was ignored: %v", status, err)
		}
		if err := e.restoreRevision(t.Context(), in, "current", "prior", nil); !errors.Is(err, errcode.WORK002) {
			t.Fatalf("rollback accepted ambiguous state %q: %v", status, err)
		}
	}
}

func TestRetireReplayAfterConcurrentContainerAndNetworkRemoval(t *testing.T) {
	in := testPlacement()
	in.RestartOrdinal = 2
	in.Docker.Operation = runtime.DockerRetire
	list := containerList(in, "candidate")
	running := inspectFixture(in, "candidate", "running", containerLabels(in))
	empty := get("/containers/json", "[]")
	e := fakeExecutor(t, engineVersion(), list, running, list, running,
		mutate("POST", "/containers/candidate/stop", ""), inspectFixture(in, "candidate", "exited", containerLabels(in)),
		exchange{method: "DELETE", path: "/containers/candidate", status: 404},
		absentWrapper(in), networkList(in), inspectNetworkFixture(in, true), empty,
		exchange{method: "DELETE", path: "/networks/network-id", status: 404}, empty,
		engineVersion(), empty, empty, absentWrapper(in), get("/networks", "[]"), empty)
	for range 2 {
		assertApply(t, e, in, runtime.OutcomeObserved, nil)
	}
}

func TestSameOrdinalReadinessFailureKeepsAppliedInstance(t *testing.T) {
	in := testPlacement()
	in.RestartOrdinal = 2
	in.Docker.Availability = "stateful"
	list := containerList(in, "current")
	running := inspectFixture(in, "current", "running", containerLabels(in))
	e := fakeExecutor(t, engineVersion(), list, running, list, running, networkList(in), inspectNetworkFixture(in, true),
		inspectedImage(imageReference(in)), running, inspectFixture(in, "current", "exited", containerLabels(in)))
	applied := commitStandaloneInstance(t, e, in, work.ID{4})
	in.Resource.Generation++
	in.Resource.Fence++
	assertApply(t, e, in, runtime.OutcomeRejected, errcode.RUN002)
	root, lock, err := e.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	got, err := e.applied(t.Context(), root, in.Resource.ID)
	if err != nil || got != applied {
		t.Fatalf("같은 순번의 준비 실패 후 적용 기록 = %+v, %v, 기대 = %+v", got, err, applied)
	}
}
