package rest

import (
	"testing"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestApplicationViewPreservesReleaseStatus(t *testing.T) {
	for _, phase := range []string{"Ready", "Degraded", "Mixed", "Progressing", ""} {
		row := ports.HierarchyRecord{Spec: []byte("{}"), Phase: phase, Generation: 8}
		want := phase
		if phase == "" {
			want = "Unknown"
		} else {
			row.ObservedGeneration = 7
		}
		app, err := applicationView(model.ScopeRef{}, row)
		if err != nil {
			t.Fatal(err)
		}
		if app.Status == nil || string(app.Status.Phase) != want ||
			app.Status.ObservedGeneration != int(row.ObservedGeneration) || app.Metadata.Generation != 8 {
			t.Fatalf("release %q, got %+v", phase, app)
		}
	}
}

// status.placements names the declared placements' IDs in spec order. A stored
// placement the spec no longer declares is not listed, and an application
// without stored placements has no field.
func TestApplicationViewNamesPlacements(t *testing.T) {
	spec := []byte(`{"services":{"web":{"type":"web","image":"nginx"}},"placements":[` +
		`{"name":"primary","service":"web","groupRef":"00000000-0000-4000-8000-000000000001","replicas":2},` +
		`{"name":"canary","service":"web","groupRef":"00000000-0000-4000-8000-000000000001","replicas":1}]}`)
	row := ports.HierarchyRecord{Spec: spec, Placements: map[string]work.ID{"canary": {2}, "primary": {1}, "retired": {3}}}
	app, err := applicationView(model.ScopeRef{}, row)
	if err != nil {
		t.Fatal(err)
	}
	if app.Status.Placements == nil {
		t.Fatal("placements missing")
	}
	got := *app.Status.Placements
	if len(got) != 2 || got[0].Name != "primary" || got[0].PlacementRef != [16]byte(work.ID{1}) ||
		got[1].Name != "canary" || got[1].PlacementRef != [16]byte(work.ID{2}) {
		t.Fatalf("placements = %+v", got)
	}
	row.Placements = nil
	if app, err := applicationView(model.ScopeRef{}, row); err != nil || app.Status.Placements != nil {
		t.Fatalf("no stored placements showed %v, %v", app.Status.Placements, err)
	}
}
