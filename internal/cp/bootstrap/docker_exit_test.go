package bootstrap

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

type dockerExitTx struct {
	observationFixtureTx
	evidence []runtime.WorkloadEvidence
}

func (tx *dockerExitTx) RecordRolloutWorkloadEvidence(_ context.Context, proof runtime.WorkloadEvidence, _ string, _ []byte,
	verify func([32]byte) ([]byte, error)) error {
	if _, err := verify([32]byte(tx.key)); err != nil {
		return err
	}
	tx.evidence = append(tx.evidence, proof)
	return nil
}

func TestDockerExitKeepsSignedStatusWithoutServingOrPendingRollout(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ref := runtime.ResourceRef{ID: work.ID{1}, Generation: 2}
	applied := runtime.AppliedResource{Generation: ref.Generation, RevisionID: work.ID{4}, WorkDigest: work.Digest{5},
		OperationID: work.ID{6}, Step: 1, RestartOrdinal: 9}
	stopped := runtime.DockerReplica{Resource: ref, PlacementID: work.ID{7}, Slot: 2,
		RevisionID: applied.RevisionID, RestartOrdinal: 9, ImageDigest: work.Digest{8}, SpecDigest: work.Digest{9},
		RestartCount: 3, LastExitCode: new(uint32(137)), OOMKilled: true}
	previous := stopped
	previous.RestartOrdinal, previous.LastExitCode = 8, new(uint32(0))
	now := time.Now()
	report := signedResourceObservation(t, private, now, func(report *agentwire.Observation) {
		sample := agentwire.RuntimeObservation(ref, runtime.Observation{
			ObservedAt: now, RevisionID: applied.RevisionID, Docker: []runtime.DockerReplica{previous, stopped}}, applied)
		report.Resources = sample.Resources
	})
	if agentwire.HasDockerServing(report) || report.Resources[0].PrivateUplink != "" {
		t.Fatal("a stopped instance cannot establish a serving endpoint")
	}
	process := func() (*dockerExitTx, error) {
		t.Helper()
		frame, err := agentwire.WorkloadEvidenceFrame(report)
		if err != nil {
			t.Fatal(err)
		}
		tx := &dockerExitTx{observationFixtureTx: observationFixtureTx{key: public}}
		handled, err := ProcessRuntimeReportFrame(t.Context(), tx, frame)
		if !handled {
			t.Fatal("Docker workload report was not handled")
		}
		return tx, err
	}
	tx, err := process()
	if err != nil || len(tx.signed) != 1 || len(tx.evidence) != 1 || tx.evidence[0].Ready ||
		tx.reports[0].DockerServing || !tx.reports[0].DockerWorkload {
		t.Fatalf("exit was not kept as unready: %+v %v", tx, err)
	}
	var got map[string]any
	if err := json.Unmarshal(tx.signed[0].Observation, &got); err != nil || got["last_exit_code"] != float64(137) ||
		got["restart_count"] != float64(3) || got["restart_ordinal"] != "9" || got["oom_killed"] != true ||
		got["placement_id"] != stopped.PlacementID.String() || got["slot"] != float64(2) {
		t.Fatalf("stored exit = %v, err = %v", got, err)
	}
	report.Resources[0].RestartCount++
	if tx, err := process(); !errors.Is(err, errcode.AGENT003) || len(tx.signed) != 0 || len(tx.evidence) != 0 {
		t.Fatalf("modified counter was accepted: %+v, %v", tx, err)
	}
}
