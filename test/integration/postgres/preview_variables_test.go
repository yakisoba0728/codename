//go:build integration

package postgres_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func (f *previewFixture) seedSecret(t *testing.T, project, environment, key string, versions int) []work.ID {
	t.Helper()
	ref := newFixtureID(t)
	f.exec(t, "INSERT INTO codename.secret_refs(org_id,id,project_id,environment_id,secret_key,delivery_mode) VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,'file')",
		f.org.String(), ref.String(), project, environment, key)
	ids := make([]work.ID, versions)
	for i := range ids {
		ids[i] = newFixtureID(t)
		f.exec(t, "INSERT INTO codename.secret_versions(org_id,secret_id,id,version_no,purpose) VALUES ($1,$2,$3,$4,'runtime')",
			f.org.String(), ref.String(), ids[i].String(), i+1)
	}
	return ids
}

func (f *previewFixture) resolve(org, group work.ID, keys ...string) ([]ports.PreviewSecretRef, []string, error) {
	return f.store.ResolvePreviewSecrets(f.ctx, f.installation, f.actor, org, group, keys)
}

func TestPreviewVariablesPostgres(t *testing.T) {
	f, _ := newPreviewFixture(t)
	group := f.seedGroup(t)
	project := f.scalar(t, "SELECT project_id FROM codename.preview_groups")
	production := f.scalar(t, "SELECT id FROM codename.environments WHERE name = 'preview-environment'")
	variables := f.scalar(t, "SELECT id FROM codename.environments WHERE name = 'preview-variables'")

	projectScope := f.seedSecret(t, project, "", "DATABASE_URL", 1)
	productionDatabase := f.seedSecret(t, project, production, "DATABASE_URL", 1)
	productionKey := f.seedSecret(t, project, production, "API_KEY", 1)
	previewKey := f.seedSecret(t, project, variables, "API_KEY", 2)

	t.Run("ZeroInheritance", func(t *testing.T) {
		refs, missing, err := f.resolve(f.org, group, "API_KEY", "DATABASE_URL", "API_KEY")
		require(t, err)
		if len(refs) != 1 || refs[0].Key != "API_KEY" || work.ID(refs[0].Binding.VersionID) != previewKey[1] || refs[0].Generation != 2 {
			t.Fatalf("resolved refs = %+v, want only the latest preview API_KEY version", refs)
		}
		if !slices.Equal(missing, []string{"DATABASE_URL"}) {
			t.Fatalf("missing = %v, want [DATABASE_URL]", missing)
		}
		inherited := slices.Concat(projectScope, productionDatabase, productionKey)
		if slices.Contains(inherited, work.ID(refs[0].Binding.VersionID)) {
			t.Fatal("a project-scope or production version was returned")
		}
	})
	t.Run("ArchivedRefIsNotReturned", func(t *testing.T) {
		f.exec(t, "UPDATE codename.secret_refs SET archived_at = now() WHERE environment_id = $1", variables)
		refs, missing, err := f.resolve(f.org, group, "API_KEY")
		require(t, err)
		if len(refs) != 0 || !slices.Equal(missing, []string{"API_KEY"}) {
			t.Fatalf("archived ref resolved: %+v, missing %v", refs, missing)
		}
	})
	t.Run("PlacementRulesAreEnforced", func(t *testing.T) {
		f.exec(t, "INSERT INTO codename.environments(org_id,project_id,id,name) VALUES ($1,$2,gen_random_uuid(),'preview-pr-7')", f.org.String(), project)
		generated := f.scalar(t, "SELECT id FROM codename.environments WHERE name = 'preview-pr-7'")
		for name, environment := range map[string]string{"template environment": production, "generated environment": generated} {
			f.exec(t, "UPDATE codename.preview_groups SET variables_environment_id = $1", environment)
			if _, _, err := f.resolve(f.org, group, "API_KEY"); !errors.Is(err, errcode.REQ006) {
				t.Fatalf("%s accepted: %v", name, err)
			}
		}
		f.exec(t, "UPDATE codename.preview_groups SET variables_environment_id = $1", variables)
	})
	t.Run("OtherOrganizationSeesNothing", func(t *testing.T) {
		other := newFixtureID(t)
		f.exec(t, "INSERT INTO codename.organizations(id,installation_id,name) VALUES ($1,$2,'other')", other.String(), f.installation.String())
		if refs, _, err := f.resolve(other, group, "API_KEY"); !errors.Is(err, errcode.REQ006) || len(refs) != 0 {
			t.Fatalf("another organization resolved the group: %+v, %v", refs, err)
		}
	})
}
