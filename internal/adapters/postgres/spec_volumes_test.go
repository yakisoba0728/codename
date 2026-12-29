package postgres

import (
	"encoding/json"
	"testing"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestReviewRejectsSharedClaimsAndNonExclusiveMounts(t *testing.T) {
	raw, err := managedpg.Render("db", managedpg.Spec{Engine: "postgresql", Version: "18", VolumeClaimRef: work.ID{1}, GroupRef: work.ID{2}},
		managedpg.Volume{AccessMode: "ReadWriteOnce", ServerRef: work.ID{3}}, work.ID{4})
	if err != nil {
		t.Fatal(err)
	}
	doc := plans.SpecificationDocument{Name: "db", Kind: "Application", Spec: raw}
	other := doc
	other.Name = "second"
	if !uniqueSpecClaims([]plans.SpecificationDocument{doc}) || uniqueSpecClaims([]plans.SpecificationDocument{doc, other}) {
		t.Fatal("batch claim ownership check failed")
	}
	for _, tc := range []struct {
		name string
		edit func(*specApplication, *specService)
	}{
		{"approved", nil},
		{"unpin", func(app *specApplication, _ *specService) { app.Placements[0].Scheduling.ServerRef = work.ID{} }},
		{"replicas", func(app *specApplication, _ *specService) { app.Placements[0].Replicas = 2 }},
		{"second placement", func(app *specApplication, _ *specService) { app.Placements = append(app.Placements, app.Placements[0]) }},
		{"stateless", func(_ *specApplication, s *specService) { s.Availability = "replicated" }},
		{"read only", func(_ *specApplication, s *specService) { s.Volumes[0].ReadOnly = true }},
		{"reserved", func(_ *specApplication, s *specService) { s.Volumes[0].MountPath = "/run" }},
		{"nested", func(_ *specApplication, s *specService) {
			s.Volumes = append(s.Volumes, specMount{ClaimRef: work.ID{5}, MountPath: managedpg.MountPath + "/data"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var app specApplication
			if err := json.Unmarshal(raw, &app); err != nil {
				t.Fatal(err)
			}
			service := app.Services[managedpg.PostgreSQL]
			if tc.edit != nil {
				tc.edit(&app, &service)
			}
			app.Services[managedpg.PostgreSQL] = service
			if _, ok := singleWriterPlacement(app, managedpg.PostgreSQL); ok != (tc.edit == nil) {
				t.Fatal("incorrect placement decision")
			}
		})
	}
}
