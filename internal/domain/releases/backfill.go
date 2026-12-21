package releases

import (
	"slices"

	"github.com/codename-dev/codename/internal/platform/work"
)

// SlotEvent is one verified, completed start or retirement of a revision's
// instance on a target's slot, as the signed work and the node's receipts
// record it. A start counts with or without a failure code. A retirement
// counts only when it succeeded.
type SlotEvent struct {
	Revision  work.ID
	Ordinal   uint64
	Operation work.ID
	Retire    bool
}

// LegacyRetained reports whether the target keeps an element written before
// elements carried a restart ordinal, which only a Docker target needs filled.
func (t TargetState) LegacyRetained() bool {
	return t.Target.Ref.Kind != work.RuntimeKubernetes &&
		slices.ContainsFunc(t.Retained, func(r RetainedInstance) bool { return r.RestartOrdinal == nil })
}

// BackfillRetained fills the ordinal and creating operation of each retained
// element that has no ordinal (failed-candidate follow-up ruling R-3). The
// events are the slot's history, oldest first. An element is filled only when
// exactly one start of its revision, by one operation, has no later retirement
// and is not the serving instance. Anything else keeps the element as it is: it
// protects its revision from collection and is never reclaimed. A Kubernetes
// target identifies its elements by revision, so it is left alone. It reports
// whether an element changed.
func (t *TargetState) BackfillRetained(events []SlotEvent) bool {
	if !t.LegacyRetained() {
		return false
	}
	type instance struct {
		revision work.ID
		ordinal  uint64
	}
	open := map[instance][]work.ID{}
	for _, event := range events {
		key := instance{event.Revision, event.Ordinal}
		switch {
		case event.Retire:
			delete(open, key)
		case !slices.Contains(open[key], event.Operation):
			open[key] = append(open[key], event.Operation)
		}
	}
	kind := t.Target.Ref.Kind
	changed := false
	for i := range t.Retained {
		kept := &t.Retained[i]
		if kept.RestartOrdinal != nil {
			continue
		}
		var found []instance
		for key := range open {
			if key.revision == kept.ID && !(Instance(kept.Revision, key.ordinal)).Is(kind, t.Serving, t.AppliedOrdinal) {
				found = append(found, key)
			}
		}
		if len(found) != 1 || len(open[found[0]]) != 1 {
			continue
		}
		ordinal := found[0].ordinal
		if slices.ContainsFunc(t.Retained, func(r RetainedInstance) bool { return r.Is(kind, kept.Revision, ordinal) }) {
			continue
		}
		kept.RestartOrdinal, kept.Operation, kept.Candidate = &ordinal, open[found[0]][0], true
		changed = true
	}
	return changed
}
