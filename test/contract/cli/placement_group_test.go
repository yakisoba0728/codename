package cli_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

type placementReview struct {
	t      *testing.T
	digest string
	calls  atomic.Int32
}

func (s *placementReview) handle(w http.ResponseWriter, r *http.Request) {
	const org = orgsPath + "/" + orgID
	const servers = `{"items":[` +
		`{"kind":"Server","metadata":{"org":"` + orgID + `","uid":"` + projectID + `","name":"node-2"},"spec":{"roles":["workload"]}},` +
		`{"kind":"Server","metadata":{"org":"` + orgID + `","uid":"` + envID + `","name":"edge-1"},"spec":{"roles":["edge"]}}]}`
	const want = `{"name":"primary","baseGeneration":0,"spec":{"runtime":"docker","targetRefs":[{"kind":"Server","uid":"` +
		projectID + `"}],"edgeServerRef":"` + envID + `"}}`
	plan := `{"kind":"ChangePlan","metadata":{"org":"` + orgID + `","uid":"` + appID +
		`"},"status":{"digest":"` + s.digest + `","phase":"Ready","risk":"change","expiresAt":"2099-01-01T00:00:00Z"}}`
	if r.Header.Get("Accept") != "application/json" || r.Header.Get("Authorization") != "Bearer cdn_session_"+canary {
		s.t.Error("request did not use the selected human session")
	}
	path := r.Method + " " + r.URL.Path
	key := r.Header.Get("Idempotency-Key")
	switch s.calls.Add(1) {
	case 1:
		if path != "GET "+org+"/servers" || r.URL.Query().Encode() != "pageSize=100" || key != "" {
			s.t.Errorf("unexpected lookup: %s", path)
		}
		respond(w, 200, servers)
	case 2:
		body, err := io.ReadAll(r.Body)
		if path != "POST "+org+"/placement-groups/plan" || key == "" || err != nil || !jsonEqual(string(body), want) {
			s.t.Errorf("unexpected plan: %s %s %v", path, body, err)
		}
		respond(w, 201, plan)
	case 3:
		if path != "GET "+planPath {
			s.t.Errorf("apply must re-read only the reviewed plan: %s", path)
		}
		respond(w, 200, plan)
	case 4:
		if path != "POST "+planPath+"/apply" || key == "" || r.Header.Get("If-Match") != `"`+s.digest+`"` {
			s.t.Errorf("unexpected apply: %s", path)
		}
		respond(w, 202, operationJSON("Queued"))
	default:
		s.t.Errorf("unexpected request: %s", path)
		w.WriteHeader(500)
	}
}

func TestPlacementGroupReviewUsesSavedScopeAndPinnedServerIDs(t *testing.T) {
	server := placementReview{t: t, digest: "sha256:" + strings.Repeat("a", 64)}
	env := map[string]string{}
	options := optionsFor(t, server.handle, env)
	options.Contexts = &fakeContexts{active: "team", contexts: map[string]cli.SavedContext{"team": {
		Name: "team", Server: env["CODENAME_SERVER"], Organization: orgID, CredentialRef: "session",
	}}}
	options.LoadCredential = func(context.Context, string) (secretvalue.Value, error) {
		return secretvalue.New([]byte("cdn_session_" + canary)), nil
	}
	got := invoke(t, options, "placement-group", "set", "--name", "primary", "--server-name", "node-2", "--edge-server-name", "edge-1", "--dry-run")
	requireStatus(t, got, 0)
	apply := "codename plan apply " + appID + " --plan-digest " + server.digest
	if server.calls.Load() != 2 || !strings.Contains(got.out, apply) {
		t.Fatalf("dry run did not stop at the reviewed plan: %+v", got)
	}
	args := strings.Fields(apply)[1:]
	got = invoke(t, options, append(args, "--yes", "--no-wait", "-o", "json")...)
	requireStatus(t, got, 0)
	if server.calls.Load() != 4 || !jsonEqual(got.out, operationJSON("Queued")) {
		t.Fatalf("reviewed apply: %+v", got)
	}
}
