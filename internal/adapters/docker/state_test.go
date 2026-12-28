package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

func (e *Executor) recordFence(root *os.Root, input runtime.ResolvedPlacement) error {
	return e.recordWorkFence(root, input, work.WorkKey{}, runtime.AppliedResource{})
}

func TestFenceSurvivesRetirement(t *testing.T) {
	in := testPlacement()
	e := fakeExecutor(t)
	root, lock, err := e.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	if err := e.recordFence(root, in); err != nil {
		t.Fatal(err)
	}
	if err := e.recordFence(root, in); err != nil {
		t.Fatal(err)
	}
	in.Docker.Operation = runtime.DockerRetire
	if err := e.recordFence(root, in); err != nil {
		t.Fatal(err)
	}
	if err := e.recordFence(root, in); err != nil {
		t.Fatal(err)
	}
	in.Docker.Operation = runtime.DockerEnsure
	if err := e.recordFence(root, in); errcode.Of(err) != errcode.AGENT003 {
		t.Fatalf("같은 세대의 은퇴한 리비전 수락: %v", err)
	}
	in.Resource.Generation++
	in.Resource.Fence++
	if err := e.recordFence(root, in); err != nil {
		t.Fatal(err)
	}
	in.Resource.Fence--
	if err := e.recordFence(root, in); errcode.Of(err) != errcode.AGENT003 {
		t.Fatalf("낮은 펜스 수락: %v", err)
	}
	in.Docker.OrganizationID = work.ID{98}
	if err := e.recordFence(root, in); errcode.Of(err) != errcode.RES002 {
		t.Fatalf("다른 소유자의 펜스 수락: %v", err)
	}
	if err := root.WriteFile(e.fencePath(in.Resource.ID), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.recordFence(root, in); errcode.Of(err) != errcode.WORK002 {
		t.Fatalf("손상된 원장이 있는 상태에서 진행: %v", err)
	}
}

func commitStandaloneInstance(t *testing.T, e *Executor, in runtime.ResolvedPlacement, operation work.ID) runtime.AppliedResource {
	t.Helper()
	root, lock, err := e.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	env := operationEnvelope(t, in, operation)
	current, err := e.applied(t.Context(), root, in.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.recordWorkFence(root, in, env.Key(), current); err != nil {
		t.Fatal(err)
	}
	if err := e.recordApplied(root, in, env); err != nil {
		t.Fatal(err)
	}
	state, err := e.readFence(root, in.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	return state.Applied
}

func TestRemovedSlotStaysFencedUntilAnotherInstanceApplies(t *testing.T) {
	for _, ordinal := range []uint64{0, 3} {
		e := fakeExecutor(t)
		in := testPlacement()
		in.RestartOrdinal = ordinal
		in.Docker.PlacementID, in.Docker.Slot = work.ID{10}, 2
		commitStandaloneInstance(t, e, in, work.ID{1})
		in.Resource.Generation++
		in.Resource.Fence++
		in.Docker.Operation = runtime.DockerRetire
		for range 2 {
			if got := commitStandaloneInstance(t, e, in, work.ID{2}); got.RevisionID != (work.ID{}) {
				t.Fatalf("removed instance still serving: %+v", got)
			}
		}

		in.Docker.Operation = runtime.DockerEnsure
		// Reopen the on-disk fence as a restarted agent would. Even a failed
		// attempt to start another revision cannot revive the removed one.
		removed := in.RevisionID
		for _, tc := range []struct {
			revision work.ID
			ordinal  uint64
			want     error
		}{
			{removed, ordinal, errcode.AGENT003},
			{work.ID{20}, 0, nil},
			{removed, ordinal, errcode.AGENT003},
			{removed, 0, errcode.AGENT003},
			{removed, ordinal + 1, nil},
		} {
			in.RevisionID, in.RestartOrdinal = tc.revision, tc.ordinal
			in.Resource.Generation++
			in.Resource.Fence++
			root, lock, err := e.lock(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			err = e.recordWorkFence(root, in, work.WorkKey{OperationID: work.ID{3}}, runtime.AppliedResource{})
			_ = root.Close()
			_ = lock.Close()
			if !errors.Is(err, tc.want) {
				t.Fatalf("removed ordinal %d, request %+v: %v", ordinal, tc, err)
			}
		}
		got := commitStandaloneInstance(t, e, in, work.ID{3})
		if got.RevisionID != removed || got.RestartOrdinal != ordinal+1 {
			t.Fatalf("failed to apply a fresh instance: %+v", got)
		}
	}
}

func TestStandaloneFenceRestoresOnlyItsOwnDiscardedCandidate(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		retirePrevious, otherOperation bool
		want                           revisionInstance
	}{
		{"discard", false, false, revisionInstance{work.ID{5}, 2}},
		{"drain", true, false, revisionInstance{work.ID{6}, 0}},
		{"later retire", false, true, revisionInstance{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := fakeExecutor(t)
			in := testPlacement()
			operation := work.ID{8}
			in.RestartOrdinal = 2
			commitStandaloneInstance(t, e, in, operation)
			in.Resource.Generation++
			in.Resource.Fence++
			operation = work.ID{9}
			in.RevisionID, in.RestartOrdinal = work.ID{6}, 0
			commitStandaloneInstance(t, e, in, operation)
			commitStandaloneInstance(t, e, in, operation)
			in.Resource.Fence++
			in.Docker.Operation = runtime.DockerRetire
			if tc.retirePrevious {
				in.RevisionID, in.RestartOrdinal = work.ID{5}, 2
			}
			if tc.otherOperation {
				operation = work.ID{20}
			}
			for range 2 {
				got := commitStandaloneInstance(t, e, in, operation)
				if got.RevisionID != tc.want.Revision || got.RestartOrdinal != tc.want.Ordinal || got.Generation != in.Resource.Generation {
					t.Fatalf("applied = %+v, want instance %+v", got, tc.want)
				}
			}
		})
	}
}

func TestFenceRejectsRelativeLink(t *testing.T) {
	e := fakeExecutor(t)
	root, lock, err := e.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	in := testPlacement()
	if err := writeFence(root, "other", resourceFence{Resource: in.Resource}); err != nil {
		t.Fatal(err)
	}
	name := e.fencePath(in.Resource.ID)
	if err := root.Symlink("other", name); err != nil {
		t.Fatal(err)
	}
	if _, err := e.readFence(root, in.Resource.ID); errcode.Of(err) != errcode.WORK002 {
		t.Fatalf("fence relative link returned %v", err)
	}
}

func TestEngineLockHonorsContext(t *testing.T) {
	e := fakeExecutor(t)
	root, lock, err := e.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	second := fakeExecutor(t)
	second.stateDir = e.stateDir
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Millisecond)
	defer cancel()
	if _, _, err := second.lock(ctx); errcode.Of(err) != errcode.WORK002 {
		t.Fatalf("잠금 대기 중 취소 분류: %v", err)
	}
	second.stateDir = filepath.Join(t.TempDir(), "unsafe")
	if err := os.Mkdir(second.stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := second.lock(t.Context()); errcode.Of(err) != errcode.RUN002 {
		t.Fatalf("공유 쓰기 경계를 벗어난 원장 수락: %v", err)
	}
}
