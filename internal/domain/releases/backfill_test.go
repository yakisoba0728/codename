package releases

import (
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func legacyTarget(kind work.RuntimeKind, serving Revision, applied uint64, kept ...Revision) TargetState {
	target := TargetState{Target: Target{Ref: work.TargetRef{Kind: kind}}, Serving: serving, AppliedOrdinal: applied}
	for _, revision := range kept {
		target.Retained = append(target.Retained, RetainedInstance{Revision: revision})
	}
	return target
}

func began(revision Revision, ordinal uint64, operation byte) SlotEvent {
	return SlotEvent{Revision: revision.ID, Ordinal: ordinal, Operation: work.ID{operation}}
}

func TestBackfillFillsAnElementWithExactlyOneOpenStart(t *testing.T) {
	serving, stray := revision(1), revision(3)
	target := legacyTarget(work.RuntimeDocker, serving, 0, stray)
	events := []SlotEvent{began(serving, 0, 5), began(stray, 4, 7), began(revision(9), 1, 8)}
	if !target.BackfillRetained(events) {
		t.Fatal("the element was not filled")
	}
	got := target.Retained[0]
	if got.RestartOrdinal == nil || *got.RestartOrdinal != 4 || got.Operation != (work.ID{7}) || !got.Candidate {
		t.Fatalf("filled element: %+v", got)
	}
}

func TestBackfillIgnoresRetiredStarts(t *testing.T) {
	stray := revision(3)
	target := legacyTarget(work.RuntimeDocker, revision(1), 0, stray)
	retired := SlotEvent{Revision: stray.ID, Ordinal: 2, Operation: work.ID{8}, Retire: true}
	// The retired start does not count, so the one start after it is the only open one.
	if !target.BackfillRetained([]SlotEvent{began(stray, 2, 7), retired, began(stray, 3, 9)}) || *target.Retained[0].RestartOrdinal != 3 {
		t.Fatalf("a retired start counted: %+v", target.Retained)
	}
}

func TestBackfillLeavesAmbiguousOrAbsentHistoryAlone(t *testing.T) {
	serving, stray := revision(1), revision(3)
	cases := map[string][]SlotEvent{
		"none":                  nil,
		"retired":               {began(stray, 2, 7), {Revision: stray.ID, Ordinal: 2, Retire: true}},
		"two ordinals":          {began(stray, 2, 7), began(stray, 3, 7)},
		"two operations":        {began(stray, 2, 7), began(stray, 2, 8)},
		"only the serving one":  {began(serving, 0, 5)},
		"another revision only": {began(revision(4), 1, 7)},
	}
	for name, events := range cases {
		target := legacyTarget(work.RuntimeDocker, serving, 0, stray)
		if target.BackfillRetained(events) || target.Retained[0].RestartOrdinal != nil || target.Retained[0].Candidate {
			t.Errorf("%s: element changed: %+v", name, target.Retained[0])
		}
	}
}

func TestBackfillSkipsTheServingInstanceOfTheSameRevision(t *testing.T) {
	serving := revision(1)
	target := legacyTarget(work.RuntimeDocker, serving, 2, serving)
	// The serving instance is ordinal 2, and ordinal 5 is the one other open start.
	if !target.BackfillRetained([]SlotEvent{began(serving, 2, 5), began(serving, 5, 7)}) || *target.Retained[0].RestartOrdinal != 5 {
		t.Fatalf("the serving instance was taken: %+v", target.Retained)
	}
}

func TestBackfillLeavesKubernetesAlone(t *testing.T) {
	stray := revision(3)
	target := legacyTarget(work.RuntimeKubernetes, revision(1), 0, stray)
	if target.LegacyRetained() || target.BackfillRetained([]SlotEvent{began(stray, 1, 7)}) || target.Retained[0].RestartOrdinal != nil {
		t.Fatalf("a Kubernetes element was filled: %+v", target.Retained[0])
	}
}

func TestBackfillDoesNotDuplicateAnInstanceAlreadyRetained(t *testing.T) {
	stray := revision(3)
	target := legacyTarget(work.RuntimeDocker, revision(1), 0, stray)
	target.Retained = append(target.Retained, Instance(stray, 2))
	if target.BackfillRetained([]SlotEvent{began(stray, 2, 7)}) || target.Retained[0].RestartOrdinal != nil {
		t.Fatalf("duplicate filled: %+v", target.Retained)
	}
}
