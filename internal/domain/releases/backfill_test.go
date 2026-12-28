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
	if !target.BackfillRetained(events, nil) {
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
	if !target.BackfillRetained([]SlotEvent{began(stray, 2, 7), retired, began(stray, 3, 9)}, nil) || *target.Retained[0].RestartOrdinal != 3 {
		t.Fatalf("a retired start counted: %+v", target.Retained)
	}
}

func TestBackfillLeavesAmbiguousOrAbsentHistoryAlone(t *testing.T) {
	serving, stray := revision(1), revision(3)
	cases := map[string][]SlotEvent{
		"none":                  nil,
		"unreadable start":      {began(stray, 2, 7), {Operation: work.ID{8}}},
		"unreadable retirement": {began(stray, 2, 7), {Operation: work.ID{8}, Retire: true}},
		"retired":               {began(stray, 2, 7), {Revision: stray.ID, Ordinal: 2, Retire: true}},
		"two ordinals":          {began(stray, 2, 7), began(stray, 3, 7)},
		"two operations":        {began(stray, 2, 7), began(stray, 2, 8)},
		"only the serving one":  {began(serving, 0, 5)},
		"another revision only": {began(revision(4), 1, 7)},
	}
	for name, events := range cases {
		target := legacyTarget(work.RuntimeDocker, serving, 0, stray)
		if target.BackfillRetained(events, nil) || target.Retained[0].RestartOrdinal != nil || target.Retained[0].Candidate {
			t.Errorf("%s: element changed: %+v", name, target.Retained[0])
		}
	}
}

func TestBackfillSkipsTheServingInstanceOfTheSameRevision(t *testing.T) {
	serving := revision(1)
	target := legacyTarget(work.RuntimeDocker, serving, 2, serving)
	// The serving instance is ordinal 2, and ordinal 5 is the one other open start.
	if !target.BackfillRetained([]SlotEvent{began(serving, 2, 5), began(serving, 5, 7)}, nil) || *target.Retained[0].RestartOrdinal != 5 {
		t.Fatalf("the serving instance was taken: %+v", target.Retained)
	}
}

func TestBackfillLeavesKubernetesAlone(t *testing.T) {
	stray := revision(3)
	target := legacyTarget(work.RuntimeKubernetes, revision(1), 0, stray)
	if target.LegacyRetained() || target.BackfillRetained([]SlotEvent{began(stray, 1, 7)}, nil) || target.Retained[0].RestartOrdinal != nil {
		t.Fatalf("a Kubernetes element was filled: %+v", target.Retained[0])
	}
}

func TestBackfillDoesNotDuplicateAnInstanceAlreadyRetained(t *testing.T) {
	stray := revision(3)
	target := legacyTarget(work.RuntimeDocker, revision(1), 0, stray)
	target.Retained = append(target.Retained, Instance(stray, 2))
	if target.BackfillRetained([]SlotEvent{began(stray, 2, 7)}, nil) || target.Retained[0].RestartOrdinal != nil {
		t.Fatalf("duplicate filled: %+v", target.Retained)
	}
}

func routedTo(operation byte, revision Revision, target work.ID) RouteEvent {
	return RouteEvent{Operation: work.ID{operation}, Revision: revision.ID, Target: target}
}

func TestBackfillMarksACandidateOnlyWhenNoRouteReachedItsRevision(t *testing.T) {
	serving, stray := revision(1), revision(3)
	tid := work.ID{0xa1}
	events := []SlotEvent{began(stray, 4, 7)}
	cases := map[string]struct {
		routes    []RouteEvent
		candidate bool
	}{
		"never shifted":                 {nil, true},
		"another revision routed":       {[]RouteEvent{routedTo(7, serving, tid)}, true},
		"routed on another target":      {[]RouteEvent{routedTo(7, stray, work.ID{0xb2})}, true},
		"previously served":             {[]RouteEvent{routedTo(7, stray, tid)}, false},
		"served by an earlier route":    {[]RouteEvent{routedTo(2, stray, tid)}, false},
		"route backend bound to none":   {[]RouteEvent{{Operation: work.ID{7}, Unbound: true}}, false},
		"route work that is unreadable": {[]RouteEvent{{Unbound: true}}, false},
	}
	for name, c := range cases {
		target := legacyTarget(work.RuntimeDocker, serving, 0, stray)
		target.Target.Ref.TargetID = tid
		if !target.BackfillRetained(events, c.routes) {
			t.Errorf("%s: the element was not filled", name)
			continue
		}
		got := target.Retained[0]
		if got.RestartOrdinal == nil || *got.RestartOrdinal != 4 || got.Operation != (work.ID{7}) || got.Candidate != c.candidate {
			t.Errorf("%s: filled element %+v, candidate want %v", name, got, c.candidate)
		}
	}
}
