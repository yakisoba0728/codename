package cli_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

const (
	orgsPath            = "/api/v1/organizations"
	projectsPath        = orgsPath + "/" + orgID + "/projects"
	environmentsPath    = projectsPath + "/" + projectID + "/environments"
	selectedOrg         = `{"kind":"Organization","metadata":{"uid":"` + orgID + `","name":"default"}}`
	selectedProject     = `{"kind":"Project","metadata":{"uid":"` + projectID + `","org":"` + orgID + `","name":"shop"}}`
	selectedEnvironment = `{"kind":"Environment","metadata":{"uid":"` + envID + `","org":"` + orgID + `","project":"` + projectID + `","name":"production"}}`
)

func scopeFixture(t *testing.T, env map[string]string, items map[string]string) (cli.Options, *fakeContexts) {
	t.Helper()
	options := optionsFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Accept") != "application/json" {
			t.Error("selecting a local scope must use JSON reads only")
		}
		if r.URL.Path == projectsPath && r.URL.Query().Get("pageToken") == "" {
			respond(w, 200, `{"items":[],"nextPageToken":"page_2"}`)
			return
		}
		item, ok := items[r.URL.Path]
		if !ok {
			t.Errorf("unexpected scope read: %s", r.URL.Path)
		}
		respond(w, 200, fmt.Sprintf(`{"items":[%s]}`, item))
	}, env)
	store := &fakeContexts{active: "team", contexts: map[string]cli.SavedContext{"team": {
		Server: env["CODENAME_SERVER"], Name: "team", CredentialRef: "session",
	}}}
	options.Contexts = store
	options.LoadCredential = func(context.Context, string) (secretvalue.Value, error) {
		return secretvalue.New([]byte("cdn_session_" + canary)), nil
	}
	options.SaveScope = func(_ context.Context, before, after cli.SavedContext) error {
		if before != store.contexts["team"] || before.CredentialRef != after.CredentialRef || before.Server != after.Server {
			t.Fatal("unexpected context change")
		}
		store.contexts["team"] = after
		return nil
	}
	return options, store
}

func TestSaveScopeByNameOrID(t *testing.T) {
	items := map[string]string{orgsPath: selectedOrg, projectsPath: selectedProject, environmentsPath: selectedEnvironment}
	options, store := scopeFixture(t, map[string]string{}, items)
	for _, step := range []struct{ args, project, environment string }{
		{"--org-name default", "", ""},
		{"--project-name shop", projectID, ""},
		{"--environment-name production", projectID, envID},
		{"--org " + orgID + " --project " + projectID, projectID, ""},
		{"--org-name default --project-name shop --environment " + envID, projectID, envID},
		{"--org-name default", "", ""},
	} {
		got := invoke(t, options, strings.Fields("context set-scope -o json "+step.args)...)
		requireStatus(t, got, 0)
		var selected cli.SavedContext
		if json.Unmarshal([]byte(got.out), &selected) != nil || strings.Contains(got.out, canary) || strings.Contains(got.out, "credentialRef") {
			t.Fatal("unexpected public context result")
		}
		if selected.Organization != orgID || selected.Project != step.project || selected.Environment != step.environment {
			t.Fatalf("%q selected the wrong scope: %+v", step.args, selected)
		}
		selected.CredentialRef = "session"
		if selected != store.contexts["team"] {
			t.Fatal("printed and persisted contexts differ")
		}
	}
}

func TestScopeRejectsInvalidSelectionsBeforeSaving(t *testing.T) {
	const all = "--org-name default --project-name shop --environment-name production"
	for _, test := range []struct{ label, flags, projects, environments, override string }{
		{"ambiguous", all, selectedProject + "," + selectedProject, selectedEnvironment, ""},
		{"missing", all, "", selectedEnvironment, ""},
		{"wrong org", all, strings.Replace(selectedProject, orgID, appID, 1), selectedEnvironment, ""},
		{"wrong project", all, selectedProject, strings.Replace(selectedEnvironment, projectID, appID, 1), ""},
		{"overridden", all, selectedProject, selectedEnvironment, appID},
		{"gap", "--org-name default --environment-name production", selectedProject, selectedEnvironment, ""},
		{"missing parent", "--project-name shop", selectedProject, selectedEnvironment, ""},
		{"double selector", "--org-name default --org " + orgID, selectedProject, selectedEnvironment, ""},
		{"nonexistent id", "--org " + appID, selectedProject, selectedEnvironment, ""},
	} {
		t.Run(test.label, func(t *testing.T) {
			options, _ := scopeFixture(t, map[string]string{"CODENAME_ENVIRONMENT": test.override}, map[string]string{
				orgsPath: selectedOrg, projectsPath: test.projects, environmentsPath: test.environments,
			})
			options.SaveScope = func(context.Context, cli.SavedContext, cli.SavedContext) error {
				t.Fatal("persisted an invalid scope")
				return nil
			}
			got := invoke(t, options, strings.Fields("context set-scope "+test.flags)...)
			if got.status == 0 || strings.Contains(got.out+got.errout, canary) {
				t.Fatal("invalid selection succeeded or disclosed login details")
			}
		})
	}
}
