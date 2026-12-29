package docker

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

var (
	sourceClaim = work.ID{0x51}
	targetClaim = work.ID{0x52}
)

func jsonBody(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func volumeJSON(input runtime.ResolvedPlacement, claim work.ID) map[string]any {
	return map[string]any{"Name": volumeName(claim), "Driver": "local", "Scope": "local", "Labels": volumeLabels(input, claim)}
}

func newVolumeJSON(input runtime.ResolvedPlacement, claim work.ID) map[string]any {
	volume := volumeJSON(input, claim)
	labels := volumeLabels(input, claim)
	labels[freshVolumeLabel] = "fixture"
	volume["Labels"] = labels
	return volume
}

func volumeListing(t *testing.T, volumes ...map[string]any) exchange {
	return exchange{method: http.MethodGet, path: "/volumes", status: http.StatusOK,
		body: jsonBody(t, map[string]any{"Volumes": volumes})}
}

func archiveOut(t *testing.T, helper string, archive []byte) exchange {
	stat := base64.StdEncoding.EncodeToString([]byte(`{"name":"cn-volume","mode":2147484141}`))
	return exchange{method: http.MethodGet, path: "/containers/" + helper + "/archive", status: http.StatusOK,
		body: string(archive), header: http.Header{"X-Docker-Container-Path-Stat": {stat}},
		check: func(req *http.Request) {
			if req.URL.Query().Get("path") != volumeMount {
				t.Errorf("archive path = %q", req.URL.Query().Get("path"))
			}
		}}
}

func helperCreate(t *testing.T, claim work.ID, readOnly bool) exchange {
	return exchange{method: http.MethodPost, path: "/containers/create", status: http.StatusCreated, body: `{"Id":"helper"}`,
		check: func(req *http.Request) {
			var spec struct {
				Entrypoint []string
				HostConfig struct {
					NetworkMode    string
					ReadonlyRootfs bool
					Mounts         []struct{ Source, Target string }
				}
			}
			if err := json.NewDecoder(req.Body).Decode(&spec); err != nil {
				t.Fatal(err)
			}
			mounts := spec.HostConfig.Mounts
			if req.URL.Query().Get("name") != volumeHelperName(claim) || spec.HostConfig.NetworkMode != "none" ||
				spec.HostConfig.ReadonlyRootfs != readOnly || len(mounts) != 1 ||
				mounts[0].Source != volumeName(claim) || mounts[0].Target != volumeMount {
				t.Errorf("helper spec = %s %+v", req.URL.RawQuery, spec)
			}
		}}
}

func call(method, path string, status int) exchange {
	return exchange{method: method, path: path, status: status}
}

func writerList(t *testing.T, input runtime.ResolvedPlacement) exchange {
	labels := resourceLabels(input)
	return exchange{method: http.MethodGet, path: "/containers/json", status: http.StatusOK, body: jsonBody(t, []map[string]any{
		{"Id": "w1", "Labels": labels, "State": "running"},
		{"Id": "w0", "Labels": labels, "State": "exited"},
	})}
}

func volumeRequest() VolumeRequest {
	return VolumeRequest{Placement: testPlacement(), Claim: sourceClaim, Image: "sha256:feed"}
}

func writerState(running bool) exchange {
	state := `{"Status":"exited","Running":false}`
	if running {
		state = `{"Status":"running","Running":true}`
	}
	return get("/containers/w1/json", `{"Id":"w1","Config":{},"State":`+state+`}`)
}

func TestVolumeSnapshotRecoversUncertainStopAndChecksRunningState(t *testing.T) {
	for _, tc := range []struct {
		startStatus int
		running     bool
	}{
		{http.StatusInternalServerError, true},
		{http.StatusNoContent, false},
	} {
		executor := fakeExecutor(t,
			volumeListing(t, volumeJSON(testPlacement(), sourceClaim)), writerList(t, testPlacement()),
			call(http.MethodPost, "/containers/w1/stop", http.StatusInternalServerError),
			call(http.MethodPost, "/containers/w1/start", tc.startStatus), writerState(tc.running))
		snapshot, err := executor.VolumeSnapshot(volumeRequest())
		if err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		if _, err := snapshot.DumpVolume(t.Context(), &data); err == nil || data.Len() != 0 {
			t.Fatal("copied an uncertain writer")
		}
		if errors.Is(snapshot.Held(), ErrWritersHeld) == tc.running {
			t.Fatal("reported the start response instead of the observed writer state")
		}
	}
}

func TestVolumeSnapshotStopsWritersCopiesAndRestarts(t *testing.T) {
	input := testPlacement()
	archive := volumeTar(t, sampleVolume()...)
	executor := fakeExecutor(t,
		volumeListing(t, volumeJSON(input, sourceClaim)),
		writerList(t, input),
		call(http.MethodPost, "/containers/w1/stop", http.StatusNoContent),
		helperCreate(t, sourceClaim, true),
		archiveOut(t, "helper", archive),
		call(http.MethodDelete, "/containers/helper", http.StatusNoContent),
		call(http.MethodPost, "/containers/w1/start", http.StatusNoContent),
		writerState(true),
	)
	snapshot, err := executor.VolumeSnapshot(volumeRequest())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	evidence, err := snapshot.DumpVolume(t.Context(), &out)
	if err != nil || snapshot.Held() != nil {
		t.Fatalf("dump err=%v held=%v", err, snapshot.Held())
	}
	want, err := inspectVolumeArchive(t.Context(), bytes.NewReader(archive), sourceClaim)
	if err != nil || evidence != want || !bytes.Equal(out.Bytes(), archive) {
		t.Fatalf("evidence %+v, want %+v (%v); archive copied %t", evidence, want, err, bytes.Equal(out.Bytes(), archive))
	}
}

func TestVolumeSnapshotHoldsWhenRestartFails(t *testing.T) {
	input := testPlacement()
	archive := volumeTar(t, sampleVolume()...)
	executor := fakeExecutor(t,
		volumeListing(t, volumeJSON(input, sourceClaim)),
		writerList(t, input),
		call(http.MethodPost, "/containers/w1/stop", http.StatusNoContent),
		helperCreate(t, sourceClaim, true),
		archiveOut(t, "helper", archive),
		call(http.MethodDelete, "/containers/helper", http.StatusNoContent),
		call(http.MethodPost, "/containers/w1/start", http.StatusInternalServerError),
		writerState(false),
	)
	snapshot, err := executor.VolumeSnapshot(volumeRequest())
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := snapshot.DumpVolume(t.Context(), io.Discard)
	if err != nil || !evidence.Valid() || !errors.Is(snapshot.Held(), ErrWritersHeld) {
		t.Fatalf("dump err=%v evidence=%+v held=%v", err, evidence, snapshot.Held())
	}
}

func TestVolumeSnapshotRefusesForeignWritersAndRestartsAfterCopyFailure(t *testing.T) {
	input := testPlacement()
	foreign := testPlacement()
	foreign.ApplicationID = work.ID{0x77}
	executor := fakeExecutor(t,
		volumeListing(t, volumeJSON(input, sourceClaim)),
		exchange{method: http.MethodGet, path: "/containers/json", status: http.StatusOK,
			body: jsonBody(t, []map[string]any{{"Id": "x", "Labels": resourceLabels(foreign), "State": "running"}})},
	)
	snapshot, err := executor.VolumeSnapshot(volumeRequest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.DumpVolume(t.Context(), io.Discard); !errors.Is(err, errcode.RES002) {
		t.Fatalf("foreign writer err = %v", err)
	}
	executor = fakeExecutor(t,
		volumeListing(t, volumeJSON(input, sourceClaim)),
		exchange{method: http.MethodGet, path: "/containers/json", status: http.StatusOK,
			body: jsonBody(t, []map[string]any{{"Id": "r", "Labels": resourceLabels(input), "State": "restarting"}})},
	)
	snapshot, err = executor.VolumeSnapshot(volumeRequest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.DumpVolume(t.Context(), io.Discard); !errors.Is(err, errcode.RES002) {
		t.Fatalf("restarting writer err = %v", err)
	}

	executor = fakeExecutor(t,
		volumeListing(t, volumeJSON(input, sourceClaim)),
		writerList(t, input),
		call(http.MethodPost, "/containers/w1/stop", http.StatusNoContent),
		helperCreate(t, sourceClaim, true),
		archiveOut(t, "helper", []byte("corrupt")),
		call(http.MethodDelete, "/containers/helper", http.StatusNoContent),
		call(http.MethodPost, "/containers/w1/start", http.StatusNoContent),
		writerState(true),
	)
	snapshot, err = executor.VolumeSnapshot(volumeRequest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.DumpVolume(t.Context(), io.Discard); !errors.Is(err, errcode.RUN002) || snapshot.Held() != nil {
		t.Fatalf("copy failure err=%v held=%v", err, snapshot.Held())
	}
}

func TestVolumeRestoreWritesNewVolumeAndVerifiesReadBack(t *testing.T) {
	input := testPlacement()
	archive := volumeTar(t, sampleVolume()...)
	evidence, err := inspectVolumeArchive(t.Context(), bytes.NewReader(archive), sourceClaim)
	if err != nil {
		t.Fatal(err)
	}
	executor := fakeExecutor(t,
		volumeListing(t),
		volumeListing(t),
		exchange{method: http.MethodPost, path: "/volumes/create", status: http.StatusCreated, body: jsonBody(t, newVolumeJSON(input, targetClaim))},
		helperCreate(t, targetClaim, false),
		exchange{method: http.MethodPut, path: "/containers/helper/archive", status: http.StatusOK, check: func(req *http.Request) {
			got, err := io.ReadAll(req.Body)
			if err != nil || !bytes.Equal(got, archive) || req.URL.Query().Get("path") != "/" {
				t.Errorf("restore upload path=%q err=%v", req.URL.Query().Get("path"), err)
			}
		}},
		archiveOut(t, "helper", archive),
		call(http.MethodDelete, "/containers/helper", http.StatusNoContent),
	)
	if _, err := executor.VolumeRestore(volumeRequest(), sourceClaim); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("in-place restore err = %v", err)
	}
	restore, err := executor.VolumeRestore(volumeRequest(), targetClaim)
	if err != nil {
		t.Fatal(err)
	}
	restore.nonce = "fixture"
	if err := restore.PreflightVolume(t.Context(), bytes.NewReader(archive), evidence); err != nil {
		t.Fatal(err)
	}
	if err := restore.RestoreVolume(t.Context(), bytes.NewReader(archive), evidence); err != nil {
		t.Fatal(err)
	}
}

func TestVolumeRestoreRejectsMismatchAndReclaimsFailedVolume(t *testing.T) {
	input := testPlacement()
	archive := volumeTar(t, sampleVolume()...)
	evidence, err := inspectVolumeArchive(t.Context(), bytes.NewReader(archive), sourceClaim)
	if err != nil {
		t.Fatal(err)
	}
	altered := sampleVolume()
	altered[2].header.Uid = 0
	executor := fakeExecutor(t,
		volumeListing(t, volumeJSON(input, targetClaim)),
		volumeListing(t),
		exchange{method: http.MethodPost, path: "/volumes/create", status: http.StatusCreated, body: jsonBody(t, newVolumeJSON(input, targetClaim))},
		helperCreate(t, targetClaim, false),
		call(http.MethodPut, "/containers/helper/archive", http.StatusOK),
		archiveOut(t, "helper", volumeTar(t, altered...)),
		call(http.MethodDelete, "/containers/helper", http.StatusNoContent),
		volumeListing(t, newVolumeJSON(input, targetClaim)),
		call(http.MethodDelete, "/volumes/"+volumeName(targetClaim), http.StatusNoContent),
	)
	restore, err := executor.VolumeRestore(volumeRequest(), targetClaim)
	if err != nil {
		t.Fatal(err)
	}
	if err := restore.PreflightVolume(t.Context(), bytes.NewReader(volumeTar(t, altered...)), evidence); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("tampered archive err = %v", err)
	}
	wrongClaim := evidence
	wrongClaim.Claim = targetClaim
	if err := restore.PreflightVolume(t.Context(), bytes.NewReader(archive), wrongClaim); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("wrong claim err = %v", err)
	}
	restore.nonce = "fixture"
	if err := restore.PreflightVolume(t.Context(), bytes.NewReader(archive), evidence); !errors.Is(err, errcode.RES002) {
		t.Fatalf("existing target err = %v", err)
	}
	if err := restore.RestoreVolume(t.Context(), bytes.NewReader(archive), evidence); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("ownership drift err = %v", err)
	}
}

func TestRestoreRejectsConcurrentCreateAndUnfinishedClaims(t *testing.T) {
	input := testPlacement()
	existing := volumeJSON(input, targetClaim)
	foreign := newVolumeJSON(input, targetClaim)
	executor := fakeExecutor(t,
		volumeListing(t),
		exchange{method: http.MethodPost, path: "/volumes/create", status: http.StatusCreated, body: jsonBody(t, existing)},
		volumeListing(t, foreign),
		volumeListing(t, foreign),
	)
	restore, err := executor.VolumeRestore(volumeRequest(), targetClaim)
	if err != nil {
		t.Fatal(err)
	}
	evidence := work.VolumeEvidence{Claim: sourceClaim, Entries: 1, Content: work.Digest{1}}
	if err := restore.RestoreVolume(t.Context(), bytes.NewReader(nil), evidence); !errors.Is(err, errcode.RES002) {
		t.Fatalf("concurrent creation was not rejected: %v", err)
	}
	if err := restore.RemoveRestoredVolume(t.Context()); !errors.Is(err, errcode.RES002) {
		t.Fatalf("foreign volume removal was not rejected: %v", err)
	}
	if err := executor.requireVolume(t.Context(), input, targetClaim); !errors.Is(err, errcode.RES002) {
		t.Fatalf("pending volume was usable: %v", err)
	}
}
