package journal

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestKubernetesCandidateBecomesAppliedOnlyAfterShift(t *testing.T) {
	ctx := t.Context()
	j, err := Open(ctx, filepath.Join(t.TempDir(), "journal.sqlite"), agentID)
	check(t, err)
	t.Cleanup(func() { check(t, j.Close()) })
	resource, err := work.ParseID(resourceID)
	check(t, err)
	operation, err := work.ParseID(operationID)
	check(t, err)
	prepare := envelope()
	prepare.Input, err = workcodec.DecodeEnvelopeInput(append([]byte{0x0a, 0x26, 0x1a, 0x24}, secondID...))
	check(t, err)
	prepare.Input.GetEnsureRevision().KubernetesStage = workcodec.KubernetesPrepare
	receipt, _, err := j.Accept(ctx, prepare, "key")
	check(t, err)
	pending, err := j.CandidateWork(ctx)
	check(t, err)
	if len(pending) != 0 {
		t.Fatalf("pending work appeared as a settled candidate: %+v", pending)
	}
	receipt.ReceiptPhase, receipt.ObservedGeneration = workcodec.Completed, prepare.ResourceGeneration
	check(t, j.Finish(ctx, prepare, receipt, "key"))
	prepared := work.ResourceRef{ID: resource, Generation: 1, Fence: 1}
	candidates, err := j.CandidateWork(ctx)
	check(t, err)
	want := runtime.CandidateWork{Resource: prepared, Applied: runtime.AppliedResource{
		OperationID: operation, Step: 1, Generation: 1, WorkDigest: work.Digest(prepare.WorkDigest),
	}}
	if len(candidates) != 1 || candidates[0] != want {
		t.Fatalf("prepared candidates=%+v, want %+v", candidates, want)
	}
	applied, err := j.AppliedResources(ctx)
	check(t, err)
	if len(applied) != 0 {
		t.Fatalf("preparation published an applied resource: %+v", applied)
	}

	shift := workcodec.Clone(prepare)
	shift.Step, shift.Sequence, shift.ResourceFence = 2, 2, 2
	shift.WorkDigest[0]++
	shift.Input.GetEnsureRevision().KubernetesStage = workcodec.KubernetesShift
	receipt, _, err = j.Accept(ctx, shift, "key")
	check(t, err)
	receipt.ReceiptPhase, receipt.ObservedGeneration = workcodec.Completed, shift.ResourceGeneration
	check(t, j.Finish(ctx, shift, receipt, "key"))
	applied, err = j.AppliedResources(ctx)
	check(t, err)
	prepared.Fence = 2
	if len(applied) != 1 || applied[0] != prepared {
		t.Fatalf("applied resources=%+v, want %+v", applied, prepared)
	}
	candidates, err = j.CandidateWork(ctx)
	check(t, err)
	if len(candidates) != 0 {
		t.Fatalf("applied work still appeared as a candidate: %+v", candidates)
	}
}

type retirementInstance struct {
	id      work.ID
	ordinal uint64
}

func TestDockerRetirementPreservesServingInstanceAcrossReopen(t *testing.T) {
	const candidateOp = "00000000-0000-4000-8000-000000000009"
	a, b := retirementInstance{work.ID{1}, 4}, retirementInstance{work.ID{2}, 0}
	restarted := retirementInstance{a.id, 5}
	for _, tc := range []struct {
		name                 string
		ensure, retire, want retirementInstance
		operation            string
	}{
		{"discard", b, b, a, candidateOp},
		{"discard restart", restarted, restarted, a, candidateOp},
		{"drain", b, a, b, candidateOp},
		{"drain old instance", restarted, a, restarted, candidateOp},
		{"later operation", b, b, retirementInstance{}, targetID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "journal.sqlite")
			resource, err := work.ParseID(resourceID)
			check(t, err)
			writeRetirementSteps(t, path, [3]retirementInstance{a, tc.ensure, tc.retire}, candidateOp, tc.operation)
			j, err := Open(ctx, path, agentID)
			check(t, err)
			t.Cleanup(func() { check(t, j.Close()) })
			applied, err := j.LastApplied(ctx, resource)
			check(t, err)
			if applied.RevisionID != tc.want.id || applied.RestartOrdinal != tc.want.ordinal || applied.Step != 3 ||
				applied.WorkDigest[0] != 3 || applied.OperationID.String() != tc.operation || applied.Generation != 2 {
				t.Fatalf("applied=%+v, want %+v at retirement", applied, tc.want)
			}
			refs, err := j.AppliedResources(ctx)
			check(t, err)
			if len(refs) != 1 || refs[0] != (work.ResourceRef{ID: resource, Generation: 2, Fence: 3}) {
				t.Fatalf("retirement watermark=%+v", refs)
			}
			scopes, err := j.WorkloadScopes(ctx)
			check(t, err)
			if tc.want.id == (work.ID{}) {
				if len(scopes) != 0 {
					t.Fatalf("retired log sources = %+v", scopes)
				}
			} else if len(scopes) != 1 || scopes[0].Revision != tc.want.id || scopes[0].RestartOrdinal != tc.want.ordinal {
				t.Fatalf("log sources after retirement = %+v, want %+v", scopes, tc.want)
			}
		})
	}
}

func writeRetirementSteps(t *testing.T, path string, instances [3]retirementInstance, candidateOp, retireOp string) {
	t.Helper()
	ctx := t.Context()
	for i, inst := range instances {
		j, err := Open(ctx, path, agentID)
		check(t, err)
		env := envelope()
		env.Sequence, env.ResourceFence, env.Step = uint64(i+1), uint64(i+1), uint32(i+1)
		env.WorkDigest[0] = byte(i + 1)
		env.OperationId = []string{operationID, candidateOp, retireOp}[i]
		env.ResourceGeneration = []uint64{1, 2, 2}[i]
		var raw []byte
		if i == 2 {
			_, raw, err = workcodec.PrepareDockerRetirement(workcodec.DockerRetirementInput{
				Revision: inst.id, RestartOrdinal: inst.ordinal, DrainTimeout: time.Second})
		} else {
			_, raw, err = workcodec.PrepareDockerRevision(workcodec.DockerRevisionInput{
				Revision: inst.id, RestartOrdinal: inst.ordinal, Application: work.ID{7}, Service: work.ID{8}})
		}
		check(t, err)
		env.Input, err = workcodec.DecodeEnvelopeInput(raw)
		check(t, err)
		rec, _, err := j.Accept(ctx, env, "key")
		check(t, err)
		rec.ReceiptPhase = workcodec.Completed
		check(t, j.Finish(ctx, env, rec, "key"))
		if i == 1 {
			scopes, err := j.WorkloadScopes(ctx)
			check(t, err)
			if len(scopes) != 2 {
				t.Fatalf("log sources during replacement = %+v", scopes)
			}
		}
		check(t, j.Close())
	}
}
