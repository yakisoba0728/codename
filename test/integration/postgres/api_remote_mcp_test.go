//go:build integration

package postgres_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit/mcpoauth"
)

const remoteMCPVersion = "2026-07-28"

// Run against the API binary and the ordinary API database role. Only the
// private, loopback hop behind the configured HTTPS terminator is exercised.
func TestRemoteMCP(t *testing.T) {
	ctx, admin, dsns := migratedFixture(t)
	root, err := filepath.Abs("../../..")
	require(t, err)
	var h *hierarchyFixture
	var revision, grant work.ID
	testAPIProcessWith(t, ctx, admin, root, dsns, false, func(f *apiFixture, installation, otherOrg work.ID, key []byte) {
		h = newHierarchyFixture(t, f, admin, installation, otherOrg, dsns["api"], key)
		h.ref.ProjectID, h.ref.EnvironmentID, h.app = h.seedScopedApplication(t, h.orgID())
		revision = seedReleaseProcess(t, f.ctx, admin, h.ref, h.app, h.session)
		var origin work.ID
		require(t, admin.QueryRow(f.ctx, `SELECT origin_operation_id::text FROM codename.revisions WHERE org_id=$1 AND id=$2`,
			h.orgID(), revision).Scan((*stringID)(&origin)))
		finishFixtureRelease(t, f.ctx, admin, h.orgID(), origin, model.OperationSucceeded)
		grant = issueRemoteAIGrant(t, h)
		f.call(t, false, http.MethodGet, "/.well-known/oauth-protected-resource/mcp", "", nil, 404, nil)
	})
	issuer := mcpoauth.New(t)
	raw := issuer.Config(t, h.orgID().String(), work.ID(h.session.Subject).String(), grant.String(),
		"getEnv", "listRevision", "getRevision", "planAppDeploy", "getChangePlan")
	api, origin, stop := startRemoteMCP(t, h, raw)
	defer stop(exitDrained)
	var metadata struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
	}
	api.call(t, false, http.MethodGet, "/.well-known/oauth-protected-resource/mcp", "", nil, 200, &metadata)
	if metadata.Resource != origin+"/mcp" || len(metadata.Servers) != 1 || metadata.Servers[0] != mcpoauth.URL {
		t.Fatal("unexpected MCP resource or issuer")
	}

	token := issuer.Token(t, origin, "mcp:read mcp:plan")
	api.call(t, false, http.MethodGet, h.org, token, nil, 401, nil)
	env := map[string]any{"orgId": h.orgID().String(), "projectId": h.ref.ProjectID.String(), "environmentId": h.ref.EnvironmentID.String()}
	var visible server.Environment
	callRemoteTool(t, api, token, "env_show", env, 200, "", &visible)
	if visible.Metadata.Uid.String() != h.ref.EnvironmentID.String() {
		t.Fatal("wrong environment")
	}
	other := maps.Clone(env)
	other["orgId"] = h.other.String()
	callRemoteTool(t, api, token, "env_show", other, 200, errcode.RES001, nil)
	app := maps.Clone(env)
	app["appId"] = h.app.String()
	var page server.RevisionPage
	callRemoteTool(t, api, token, "revision_list", app, 200, "", &page)
	if len(page.Items) != 1 || page.Items[0].Metadata.Uid.String() != revision.String() {
		t.Fatal("wrong revision page")
	}

	deploy := maps.Clone(app)
	deploy["Idempotency-Key"] = rand.Text()
	deploy["body"] = map[string]any{"baseGeneration": 1, "revisionRef": revision.String()}
	callRemoteTool(t, api, issuer.Token(t, origin, "mcp:read"), "app_deploy", deploy, 403, "", nil)
	checkRemotePlanning(t, h, api, grant, token, deploy)
	_, err = admin.Exec(ctx, "UPDATE codename.api_tokens SET revoked_at=now() WHERE org_id=$1 AND id=$2", h.orgID(), grant)
	require(t, err)
	callRemoteTool(t, api, token, "env_show", env, 401, "", nil)
}

func issueRemoteAIGrant(t *testing.T, h *hierarchyFixture) work.ID {
	t.Helper()
	scope, err := model.NewTenantScope(h.principal, work.ScopeEnvironment, h.ref)
	require(t, err)
	h.clock.now = time.Unix(h.nextStep*30, 0)
	ctx := h.backend.WithSession(ports.WithRequestID(h.ctx, model.RequestID(newFixtureID(t))), h.session)
	issued := h.issueScopedToken(t, ctx, h.backend, h.auth, scope, h.session, identity.TokenSpec{
		Kind: identity.TokenAI, Scope: h.ref, Permissions: []string{"releases:read", "releases:write", "environments:read"},
		Toolsets: []string{"read", "deploy"}, Risk: model.RiskChange, IPs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	}, h.nextStep)
	issued.Value.Destroy()
	return issued.ID
}

func startRemoteMCP(t *testing.T, h *hierarchyFixture, data []byte) (*apiFixture, string, func(apiExit) string) {
	t.Helper()
	address := loopbackAddress(t, h.ctx)
	origin := "https://" + address
	_, err := h.admin.Exec(h.ctx, "UPDATE codename.installations SET management_origin=$2 WHERE id=$1", h.ref.InstallationID, origin)
	require(t, err)
	dir := filepath.Dir(h.socket)
	path := filepath.Join(dir, "remote.json")
	require(t, os.WriteFile(path, data, 0o400))
	api := *h.apiFixture
	api.origin = "http://" + address
	api.socket = filepath.Join(dir, "remote.sock")
	api.useBootstrapSocket(t, api.socket, 3*time.Second)
	_, stop := launchRoleBinary(t, h.ctx, h.binary, "api", []string{
		"CODENAME_INSTALLATION_ID=" + h.ref.InstallationID.String(), "CODENAME_MANAGEMENT_ADDRESS=" + address,
		"CODENAME_BOOTSTRAP_SOCKET=" + api.socket, "CODENAME_IDENTITY_KEY_FILE=" + filepath.Join(dir, "key"),
		"CODENAME_DATABASE_DSN_FILE=" + filepath.Join(dir, "dsn"), "CODENAME_MANAGEMENT_TLS_TERMINATION=edge",
		"CODENAME_REMOTE_MCP_FILE=" + path,
	})
	api.waitReady(t)
	return &api, origin, stop
}

func checkRemotePlanning(t *testing.T, h *hierarchyFixture, api *apiFixture, grant work.ID, token string, deploy map[string]any) {
	t.Helper()
	var plan, replay, shown server.ChangePlan
	callRemoteTool(t, api, token, "app_deploy", deploy, 200, "", &plan)
	callRemoteTool(t, api, token, "app_deploy", deploy, 200, "", &replay)
	if plan.Status == nil || plan.Status.Phase != server.ChangePlanStatusPhaseAwaitingApproval || plan.Metadata.Uid != replay.Metadata.Uid {
		t.Fatal("protected plan did not await approval or replayed as another plan")
	}
	ref := map[string]any{"planId": plan.Metadata.Uid.String()}
	callRemoteTool(t, api, token, "plan_show", ref, 200, "", &shown)
	if shown.Metadata.Uid != plan.Metadata.Uid || shown.Status == nil || shown.Status.Digest != plan.Status.Digest {
		t.Fatal("mismatched plan readback")
	}
	callRemoteTool(t, api, token, "plan_apply", ref, 400, "", nil)
	_, err := h.admin.Exec(h.ctx, "UPDATE codename.organizations SET ai_write_disabled=true WHERE id=$1", h.orgID())
	require(t, err)
	deploy["Idempotency-Key"] = rand.Text()
	request := callRemoteTool(t, api, token, "app_deploy", deploy, 200, errcode.AI001, nil)
	var recorded bool
	require(t, h.admin.QueryRow(h.ctx, `SELECT count(*)=1 AND bool_and(subject_actor=$2 AND result='denied'
        AND action='planAppDeploy' AND safe_fields->>'code'=$4)
        AND NOT EXISTS (SELECT FROM codename.operations WHERE org_id=$1 AND actor_id=$2)
        FROM codename.audit_events WHERE org_id=$1 AND request_id=$3`,
		h.orgID(), grant, request, string(errcode.AI001)).Scan(&recorded))
	if !recorded {
		t.Fatal("expected one denial attributed to the grant and no accepted operation")
	}
}

func callRemoteTool(t *testing.T, api *apiFixture, token, name string, args map[string]any, status int, code errcode.Code, out any) string {
	t.Helper()
	payload := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": remoteMCPVersion,
			"io.modelcontextprotocol/clientCapabilities": map[string]any{},
			"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "fixture", "version": "1"}},
		"name": name, "arguments": args,
	}}
	res := api.send(api.ctx, false, http.MethodPost, "/mcp", token, payload, map[string]string{
		"Accept": "application/json, text/event-stream", "Mcp-Protocol-Version": remoteMCPVersion,
		"Mcp-Method": "tools/call", "Mcp-Name": name,
	})
	require(t, res.err)
	request := res.headers.Get("X-Request-Id")
	if res.status != status || request == "" || bytes.Contains(res.body, []byte(token)) {
		t.Fatalf("%s HTTP %d, want %d with request ID and no bearer reflection", name, res.status, status)
	}
	if status != 200 {
		if (status == 401 || status == 403) && !strings.Contains(res.headers.Get("WWW-Authenticate"), "resource_metadata=") {
			t.Fatalf("%s missing OAuth challenge", name)
		}
		if status == 400 && !bytes.Contains(res.body, []byte(errcode.MCP001)) {
			t.Fatal("unknown tool did not return a safe error")
		}
		return request
	}
	var msg struct {
		Result struct {
			Content json.RawMessage `json:"structuredContent"`
			Failed  bool            `json:"isError"`
		} `json:"result"`
	}
	require(t, json.Unmarshal(res.body, &msg))
	var result struct {
		Code errcode.Code `json:"code"`
	}
	require(t, json.Unmarshal(msg.Result.Content, &result))
	if msg.Result.Failed != (code != "") || result.Code != code {
		t.Fatalf("%s returned %q, want %q", name, result.Code, code)
	}
	if out != nil {
		require(t, json.Unmarshal(msg.Result.Content, out))
	}
	return request
}
