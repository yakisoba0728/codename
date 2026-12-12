package rest

import (
	"testing"

	"github.com/codename-dev/codename/internal/model"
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
