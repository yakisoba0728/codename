package rest

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/codename-dev/codename/internal/cp/rest/mcpauth"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/testkit/mcpoauth"
	transport "github.com/codename-dev/codename/internal/transport/mcp"
)

const remoteHost = "cp.example.test:8443"
const remoteOrigin = "https://" + remoteHost

type remoteStore struct {
	organizationTokenStore
	IdentityBackend
	ports.HierarchyReader
	queries  []ports.HierarchyQuery
	budgets  []string
	limited  bool
	restarts int
}

func (s *remoteStore) InIdentityTx(ctx context.Context, _ work.ID, fn func(context.Context, identity.Rows) error) error {
	return fn(ctx, s)
}

func (s *remoteStore) RemoteAIGrant(_ context.Context, grant identity.RemoteAIGrant) (identity.TokenRecord, error) {
	if s.token.ID != grant.Token || s.token.Issuer != grant.User || s.token.Scope.OrganizationID != grant.Organization {
		return identity.TokenRecord{}, errcode.AUTH001
	}
	return s.token, nil
}

func (s *remoteStore) CountAIRequest(_ context.Context, scope model.TenantScope, _ model.Action, budget ports.RequestBudget) error {
	if scope.Subject().Kind() != model.SubjectAutomation || scope.Subject().ID() != model.SubjectID(s.token.ID) || scope.Ref() != s.token.Scope {
		return errcode.AUTH002
	}
	s.budgets = append(s.budgets, budget.Purpose)
	if s.limited {
		return errcode.AI003
	}
	return nil
}

func (s *remoteStore) ReadHierarchy(ctx context.Context, q ports.HierarchyQuery) ([]ports.HierarchyRecord, error) {
	if Principal(ctx).Kind() != model.SubjectAutomation || Principal(ctx).ID() != model.SubjectID(s.token.ID) ||
		q.Scope.OrganizationID != s.token.Scope.OrganizationID || PeerAddress(ctx) != "192.0.2.17" {
		return nil, errcode.AUTH002
	}
	s.queries = append(s.queries, q)
	if q.Kind != "Organization" {
		return nil, nil
	}
	now := time.Now().UTC()
	return []ports.HierarchyRecord{{ID: q.Scope.OrganizationID, Name: "demo", Generation: 1, Version: 1, CreatedAt: now, UpdatedAt: now}}, nil
}

func (s *remoteStore) restart(ctx context.Context, actor ports.Principal, req server.PlanAppRestartRequestObject) (server.PlanCreatedJSONResponse, error) {
	if actor.Kind() != model.SubjectAutomation || actor.ID() != model.SubjectID(s.token.ID) || req.OrgId != server.UID(s.token.Scope.OrganizationID) ||
		req.Params.IdempotencyKey != "mcp-test-idempotency-key" || req.Body == nil || req.Body.BaseGeneration != 7 || authSession(ctx).session.ID != (work.ID{}) {
		return server.PlanCreatedJSONResponse{}, errcode.AUTH002
	}
	s.restarts++
	return server.PlanCreatedJSONResponse{}, errcode.AI001
}

type mcpFixture struct {
	store  *remoteStore
	issuer *mcpoauth.Issuer
	audit  *webAudit
	deps   Dependencies
	config Config
	raw    []byte
}

func newMCPFixture(t *testing.T) *mcpFixture {
	t.Helper()
	install, org := work.ID{1}, work.ID{2}
	token := identity.TokenRecord{
		TokenSpec: identity.TokenSpec{Kind: identity.TokenAI, Scope: model.ScopeRef{InstallationID: install, OrganizationID: org},
			Toolsets: []string{"read", "deploy"}, Permissions: []string{"organizations:read", "applications:read", "releases:write"}, Risk: model.RiskChange},
		ID: work.ID{3}, Issuer: model.SubjectID{4}, TrustGeneration: 1, CredentialGeneration: 1, ExpiresAt: time.Now().Add(time.Hour),
	}
	store := &remoteStore{organizationTokenStore: organizationTokenStore{token: token}}
	key := secretvalue.New(bytes.Repeat([]byte{1}, 32))
	defer key.Destroy()
	service, err := identity.New(store, clock.Real{}, id.Random{}, install, key)
	if err != nil {
		t.Fatal(err)
	}
	f := &mcpFixture{store: store, issuer: mcpoauth.New(t), audit: &webAudit{}, config: Config{
		ManagementOrigin: remoteOrigin, AccessProfile: "lan", TLSTermination: "local",
	}}
	f.raw = f.issuer.Config(t, org.String(), work.ID(token.Issuer).String(), token.ID.String(), "listOrg", "getOrg", "listApp", "planAppRestart")
	f.deps = IdentityDependencies(service, store, model.InstallAction{}, func(context.Context) (AccessState, error) { return AccessState{Ready: true}, nil })
	f.deps.Hierarchy, f.deps.HierarchyInstallation, f.deps.HierarchyCursorKey = store, install, work.Digest{5}
	f.deps.RequestAudit, f.deps.PlanAppRestart = f.audit, store.restart
	f.deps.RemoteMCP = func() ([]byte, error) { return f.raw, nil }
	return f
}

func (f *mcpFixture) routers(t *testing.T) *Routers {
	t.Helper()
	routers, err := New(t.Context(), f.config, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	return routers
}

// The official Streamable client runs entirely in memory, including discovery.
type remoteHTTP struct {
	handler http.Handler
	token   string
}

func (rt remoteHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != remoteHost || req.URL.Path != mcpauth.Path {
		return nil, errors.New("unexpected destination")
	}
	r := req.Clone(req.Context())
	r.Host, r.URL.Scheme, r.URL.Host, r.RemoteAddr = remoteHost, "", "", "192.0.2.17:3000"
	r.RequestURI = r.URL.RequestURI()
	r.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
	r.Header.Set("Authorization", "Bearer "+rt.token)
	r.Header.Set("X-Forwarded-For", "192.0.2.28")
	w := httptest.NewRecorder()
	rt.handler.ServeHTTP(w, r)
	res := w.Result()
	res.Request = req
	return res, nil
}

func TestRemoteMCPStreamableClientUsesRESTAuthorization(t *testing.T) {
	f := newMCPFixture(t)
	routers := f.routers(t)
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "contract", Version: "1"}, nil)
	httpClient := &http.Client{Transport: remoteHTTP{routers.management, f.issuer.Token(t, remoteOrigin, "mcp:read mcp:plan")}}
	session, err := client.Connect(t.Context(), &mcpsdk.StreamableClientTransport{Endpoint: remoteOrigin + mcpauth.Path, HTTPClient: httpClient, MaxRetries: -1},
		&mcpsdk.ClientSessionOptions{ProtocolVersion: transport.ProtocolVersion})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	checkRemoteTools(t, session)
	org := f.store.token.Scope.OrganizationID.String()
	call := func(name string, args map[string]any, wantCode string) {
		t.Helper()
		result, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		out, err := json.Marshal(result.StructuredContent)
		if err != nil || result.IsError != (wantCode != "") || wantCode != "" && !bytes.Contains(out, []byte(wantCode)) || wantCode == "" && !bytes.Contains(out, []byte(org)) {
			t.Fatalf("%s returned %s (%v)", name, out, err)
		}
	}
	call("org_list", map[string]any{"pageSize": 1}, "")
	call("org_show", map[string]any{"orgId": org}, "")
	call("org_show", map[string]any{"orgId": work.ID{99}.String()}, string(errcode.RES001))
	if len(f.store.queries) != 2 || f.store.queries[0].Limit != 2 {
		t.Fatalf("unsafe organization read: %+v", f.store.queries)
	}
	args := map[string]any{"orgId": org, "projectId": work.ID{10}.String(), "environmentId": work.ID{11}.String(), "appId": work.ID{12}.String(),
		"Idempotency-Key": "mcp-test-idempotency-key", "body": map[string]any{"baseGeneration": 7}}
	call("app_restart", args, string(errcode.AI001))
	if f.store.restarts != 1 || !slices.Equal(f.store.budgets, []string{"ai-read", "ai-read", "ai-read", "ai-read", "ai-read", "ai-plan"}) {
		t.Fatalf("plans=%d, budgets=%v", f.store.restarts, f.store.budgets)
	}
	denied := f.audit.rejected("planAppRestart")
	if len(denied) != 1 || denied[0].Subject != model.SubjectID(f.store.token.ID) || denied[0].Organization != f.store.token.Scope.OrganizationID ||
		denied[0].Code != string(errcode.AI001) || denied[0].PathIDs["appId"] != args["appId"] {
		t.Fatalf("actual plan audit missing: %+v", denied)
	}
	if _, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: "plan_apply", Arguments: args}); err == nil || !strings.Contains(err.Error(), "E-MCP-001") {
		t.Fatalf("unregistered apply: %v", err)
	}
	f.store.token.RevokedAt = time.Now()
	if _, err = session.ListTools(t.Context(), nil); err == nil {
		t.Fatal("revoked credential still listed tools")
	}
}

func checkRemoteTools(t *testing.T, session *mcpsdk.ClientSession) {
	t.Helper()
	list, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		if tool.Name == "app_restart" && (!strings.Contains(tool.Description, "ChangePlan") || strings.Contains(tool.Description, "plan_apply")) {
			t.Errorf("remote description invites apply: %s", tool.Description)
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"app_list", "app_restart", "org_list", "org_show"}) {
		t.Fatalf("tools: %v", names)
	}
}
