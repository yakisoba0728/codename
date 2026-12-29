package rest

import (
	"context"
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestRegistrySummaryIncludesCurrentTrustGeneration(t *testing.T) {
	r := ports.RegistryRecord{SupplyMetadata: ports.SupplyMetadata{Generation: 26}}
	if got := registryView(r); got.Generation == nil || *got.Generation != 26 {
		t.Fatal("missing generation for OCI approvals")
	}
	for _, invalid := range []work.Generation{0, ^work.Generation(0)} {
		r.Generation = invalid
		if got := registryView(r); got.Generation != nil {
			t.Fatal("published a generation outside the API range")
		}
	}
}

func TestManagementViewsIncludeEditCoordinates(t *testing.T) {
	src := sourceView(ports.SourceRecord{SupplyMetadata: ports.SupplyMetadata{Generation: 3}}, false)
	if src.Generation == nil || *src.Generation != 3 {
		t.Fatal("missing source generation")
	}
	ref := model.ScopeRef{InstallationID: work.ID{1}, OrganizationID: work.ID{2}}
	row := ports.BackupDestinationRecord{}
	row.Generation = 8
	dest, _, err := backupDestinationView(ref, row)
	if err != nil || dest.InstallationRef == nil || work.ID(*dest.InstallationRef) != ref.InstallationID ||
		dest.OrganizationRef == nil || work.ID(*dest.OrganizationRef) != ref.OrganizationID ||
		dest.Generation == nil || *dest.Generation != 8 {
		t.Fatal("missing destination generation or installation scope", err)
	}
}

func TestSecretViewReturnsOnlyAnEligibleVersionReference(t *testing.T) {
	org := work.ID{1}
	record := ports.SecretRecord{
		SupplyMetadata: ports.SupplyMetadata{ID: work.ID{2}, Name: "REGISTRY_READ", Generation: 3},
		VersionID:      work.ID{4}, Version: 2, Purpose: "registry-pull",
	}
	status := secretView(org, record).Status
	if status.VersionRef == nil || work.ID(*status.VersionRef) != record.VersionID || status.Purpose == nil ||
		string(*status.Purpose) != string(record.Purpose) || status.Version == nil || *status.Version != 2 {
		t.Fatal("missing current version identity or purpose")
	}
	for name, change := range map[string]func(*ports.SecretRecord){
		"revoked":     func(r *ports.SecretRecord) { r.Version = 0 },
		"held":        func(r *ports.SecretRecord) { r.NeedsReview = true },
		"managed":     func(r *ports.SecretRecord) { r.PlatformGenerated = true },
		"unavailable": func(r *ports.SecretRecord) { r.VersionID = work.ID{} },
		"internal":    func(r *ports.SecretRecord) { r.Purpose = "connector" },
		"unknown":     func(r *ports.SecretRecord) { r.Purpose = "unknown" },
	} {
		t.Run(name, func(t *testing.T) {
			row := record
			change(&row)
			view := secretView(org, row).Status
			if view.VersionRef != nil || view.Purpose != nil {
				t.Fatal("published an ineligible version as a credential")
			}
		})
	}
}

var errSupplyReached = errors.New("registry plan reached the store")

type reachedSupply struct{ ports.SupplyReader }

func (reachedSupply) NamedSupplyID(context.Context, ports.TenantScope, model.Action, string) (work.ID, error) {
	return work.ID{}, errSupplyReached
}

// The API refuses an internal registry origin before planning, apart from the store's own check.
func TestRegistryPlanRefusesInternalOrigins(t *testing.T) {
	actor, err := model.NewSubject(model.SubjectID{1}, model.SubjectHuman)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(t.Context(), principalKey{}, actor)
	s := strictServer{deps: Dependencies{Supply: &SupplyDependencies{Reader: reachedSupply{}, Installation: work.ID{2}}}}
	plan := func(origin string) error {
		_, err := s.planRegistrySet(ctx, server.PlanRegistrySetRequestObject{OrgId: server.UID{3},
			Params: server.PlanRegistrySetParams{IdempotencyKey: "registry-origin"},
			Body:   &server.RegistryPlan{Name: "registry", Origin: origin, Repository: "fixture/app"}})
		return err
	}
	if err := plan("https://registry.example.test"); !errors.Is(err, errSupplyReached) {
		t.Fatalf("public registry origin was not planned: %v", err)
	}
	for _, origin := range []string{"https://169.254.169.254", "https://127.0.0.1:5000", "https://[::1]", "https://10.0.0.1"} {
		if err := plan(origin); !errors.Is(err, errcode.REQ006) {
			t.Errorf("%s: error = %v, want E-REQ-006", origin, err)
		}
	}
}
