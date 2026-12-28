package rest

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestApplicationViewDistinguishesExitedAndUnobservedServices(t *testing.T) {
	row := ports.HierarchyRecord{Spec: []byte("{}"), Phase: "Ready", Generation: 5}
	prior, err := applicationView(model.ScopeRef{}, row)
	if err != nil || prior.Status.Services != nil {
		t.Fatalf("absent samples = %+v, %v", prior.Status, err)
	}
	at := time.Unix(12345, 0).UTC()
	row.Services = []ports.ServiceObservation{
		{Name: "web", ReadyReplicas: 1, Restarts: 2, LastExitCode: new(137), OOMKilled: true, ObservedAt: at},
		{Name: "job", LastExitCode: new(0), ObservedAt: at},
		{Name: "worker", ReadyReplicas: 1, ObservedAt: at},
	}
	app, err := applicationView(model.ScopeRef{}, row)
	if err != nil || app.Status.Services == nil || app.Metadata.ResourceVersion == prior.Metadata.ResourceVersion || app.Status.Phase != prior.Status.Phase {
		t.Fatalf("reported application = %+v, %v", app, err)
	}
	got := *app.Status.Services
	if len(got) != 3 || got[0].ReadyReplicas != 1 || got[0].ObservedAt != at || *got[0].LastExitCode != 137 || !*got[0].OomKilled ||
		*got[0].Restarts != 2 || *got[1].LastExitCode != 0 || got[2].LastExitCode != nil || *got[2].Restarts != 0 {
		t.Fatalf("services = %+v", got)
	}
}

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
