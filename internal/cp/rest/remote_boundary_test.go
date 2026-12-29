package rest

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/cp/rest/mcpauth"
	"github.com/codename-dev/codename/internal/cp/rest/release"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	transport "github.com/codename-dev/codename/internal/transport/mcp"
)

func remoteRequest(t *testing.T, token, method, tool string, args map[string]any) *http.Request {
	t.Helper()
	params := map[string]any{"_meta": map[string]any{
		"io.modelcontextprotocol/protocolVersion":    transport.ProtocolVersion,
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "fixture", "version": "1"},
	}}
	if tool != "" {
		params["name"], params["arguments"] = tool, args
	}
	data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, mcpauth.Path, bytes.NewReader(data))
	r.Host, r.RemoteAddr = remoteHost, "192.0.2.17:5000"
	r.TLS = &tls.ConnectionState{Version: tls.VersionTLS13}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Mcp-Method", method)
	r.Header.Set("Mcp-Protocol-Version", transport.ProtocolVersion)
	if tool != "" {
		r.Header.Set("Mcp-Name", tool)
	}
	return r
}

func requestStatus(t *testing.T, handler http.Handler, r *http.Request, status int) *httptest.ResponseRecorder {
	t.Helper()
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, r)
	if out.Code != status || out.Header().Get("Cache-Control") != "no-store" || out.Header().Get("X-Request-Id") == "" ||
		out.Header().Get("Set-Cookie") != "" || out.Header().Get("Mcp-Session-Id") != "" || out.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("got HTTP %d, want %d and no cross-origin or session headers", out.Code, status)
	}
	return out
}

func TestRemoteMCPOnlyOnConfiguredManagement(t *testing.T) {
	f := newMCPFixture(t)
	enabled := f.routers(t)
	source := f.deps.RemoteMCP
	f.deps.RemoteMCP = nil
	off := f.routers(t)
	f.deps.RemoteMCP = source
	token := f.issuer.Token(t, remoteOrigin, mcpauth.Read)
	for _, h := range []http.Handler{off.management, enabled.unix, enabled.webhook} {
		for _, path := range []string{mcpauth.Path, mcpauth.MetadataPath} {
			r := remoteRequest(t, token, "tools/list", "", nil)
			r.URL.Path = path
			if path == mcpauth.MetadataPath {
				r.Method = http.MethodGet
			}
			out := httptest.NewRecorder()
			h.ServeHTTP(out, r)
			if out.Code != 404 {
				t.Fatalf("%s was exposed (HTTP %d)", path, out.Code)
			}
		}
	}
	for _, test := range []struct {
		name  string
		alter func(*Config, *Dependencies)
	}{
		{"public", func(c *Config, _ *Dependencies) { c.AccessProfile = "public" }},
		{"HTTP", func(c *Config, _ *Dependencies) { c.ManagementOrigin = "http://127.0.0.1" }},
		{"unknown TLS", func(c *Config, _ *Dependencies) { c.TLSTermination = "" }},
		{"audit disabled", func(_ *Config, d *Dependencies) { d.RequestAudit = nil }},
		{"unavailable operation", func(_ *Config, d *Dependencies) { d.PlanAppRestart = nil }},
		{"no identity", func(_ *Config, d *Dependencies) { d.Identity = nil }},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg, deps := f.config, f.deps
			test.alter(&cfg, &deps)
			if _, err := New(t.Context(), cfg, deps); err == nil {
				t.Fatal("accepted unusable transport")
			}
		})
	}
	meta := remoteRequest(t, "", "tools/list", "", nil)
	meta.URL.Path, meta.Method = mcpauth.MetadataPath, http.MethodGet
	metadata := requestStatus(t, enabled.management, meta, 200)
	var resource struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
		Scopes   []string `json:"scopes_supported"`
	}
	if json.Unmarshal(metadata.Body.Bytes(), &resource) != nil || resource.Resource != remoteOrigin+mcpauth.Path ||
		len(resource.Servers) != 1 || !slices.Equal(resource.Scopes, []string{mcpauth.Read, mcpauth.Plan}) ||
		strings.Contains(metadata.Body.String(), f.store.token.ID.String()) {
		t.Fatal("incorrect protected resource metadata")
	}
	meta.Header.Set("Origin", "https://other.example.test")
	requestStatus(t, enabled.management, meta, 403)
	unauthorized := requestStatus(t, enabled.management, remoteRequest(t, "", "tools/list", "", nil), 401)
	if !strings.Contains(unauthorized.Header().Get("WWW-Authenticate"), remoteOrigin+mcpauth.MetadataPath) {
		t.Fatal("missing MCP metadata challenge")
	}
	// The management API does not treat an OAuth access token as a CP credential.
	api := remoteRequest(t, token, "tools/list", "", nil)
	api.Method, api.URL.Path, api.Body, api.ContentLength = http.MethodGet, "/api/v1/organizations", http.NoBody, 0
	api.Header.Set("Accept", "application/json")
	api.Header.Set("Codename-MCP-Grant", f.store.token.ID.String())
	requestStatus(t, enabled.management, api, 401)
}

func TestRemoteMCPRejectsAmbiguousInputAndOffOriginRequests(t *testing.T) {
	f := newMCPFixture(t)
	h := f.routers(t).management
	token := f.issuer.Token(t, remoteOrigin, mcpauth.Read)
	for _, test := range []struct {
		name   string
		status int
		alter  func(*http.Request)
	}{
		{"foreign host", 403, func(r *http.Request) { r.Host = "app.example.test" }},
		{"foreign origin", 403, func(r *http.Request) { r.Header.Set("Origin", "https://app.example.test") }},
		{"origin twice", 403, func(r *http.Request) { r.Header["Origin"] = []string{remoteOrigin, remoteOrigin} }},
		{"unencrypted", 403, func(r *http.Request) { r.TLS = nil }},
		{"query token", 400, func(r *http.Request) { r.URL.RawQuery = "access_token=synthetic" }},
		{"session cookie", 401, func(r *http.Request) { r.Header.Set("Cookie", "session=synthetic") }},
		{"duplicate bearer", 401, func(r *http.Request) { r.Header.Add("Authorization", "Bearer "+token) }},
		{"AI token", 401, func(r *http.Request) { r.Header.Set("Authorization", "Bearer cdn_ai_synthetic") }},
		{"method", 405, func(r *http.Request) { r.Method = http.MethodGet }},
		{"MCP session", 400, func(r *http.Request) { r.Header.Set("Mcp-Session-Id", "synthetic") }},
		{"protocol", 400, func(r *http.Request) { r.Header.Set("Mcp-Protocol-Version", "2025-03-26") }},
		{"duplicate version", 400, func(r *http.Request) { r.Header.Add("Mcp-Protocol-Version", transport.ProtocolVersion) }},
		{"bad method header", 400, func(r *http.Request) { r.Header.Set("Mcp-Method", "tools/call") }},
		{"accept", 400, func(r *http.Request) { r.Header.Set("Accept", "application/json") }},
		{"form", 415, func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := remoteRequest(t, token, "tools/list", "", nil)
			test.alter(r)
			out := requestStatus(t, h, r, test.status)
			if strings.Contains(out.Body.String(), token) || strings.Contains(out.Body.String(), "synthetic") {
				t.Fatal("credentials echoed")
			}
		})
	}
	r := remoteRequest(t, token, "tools/list", "", nil)
	r.Body = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(strings.Repeat("x", transport.MaxInputFrame+1))).Body
	requestStatus(t, h, r, 413)
	for _, bad := range []string{`[{"id":1}]`, `{"id":1,"method":"tools/list","method":"tools/list"}`, `{"method":"tools/list"}`} {
		r = remoteRequest(t, token, "tools/list", "", nil)
		r.Body = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(bad)).Body
		requestStatus(t, h, r, 400)
	}
	if len(f.store.queries) != 0 || f.store.restarts != 0 {
		t.Fatal("invalid input reached a business handler")
	}
}

func TestRemoteMCPProxyRequiresPinnedHostAndLoopback(t *testing.T) {
	f := newMCPFixture(t)
	f.config.AccessProfile, f.config.TLSTermination = "tailscale", "tailscale"
	h := f.routers(t).management
	token := f.issuer.Token(t, remoteOrigin, mcpauth.Read)
	for _, test := range []struct {
		host, origin, peer string
		status             int
	}{
		{remoteHost, remoteOrigin, "127.0.0.1:2222", 200},
		{remoteHost, "", "[::1]:2222", 200},
		{"other.example.test", remoteOrigin, "127.0.0.1:2222", 403},
		{remoteHost, "https://other.example.test", "127.0.0.1:2222", 403},
		{remoteHost, remoteOrigin, "192.0.2.5:2222", 403},
	} {
		r := remoteRequest(t, token, "tools/list", "", nil)
		r.TLS, r.Host, r.RemoteAddr = nil, test.host, test.peer
		if test.origin != "" {
			r.Header.Set("Origin", test.origin)
		}
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9000}))
		requestStatus(t, h, r, test.status)
	}
}

type remoteBody struct {
	io.ReadCloser
	onRead func()
}

func (b remoteBody) Read(dst []byte) (int, error) {
	b.onRead()
	return b.ReadCloser.Read(dst)
}

func TestRemoteMCPRechecksBindingAfterReadingFrame(t *testing.T) {
	f := newMCPFixture(t)
	h := f.routers(t).management
	token := f.issuer.Token(t, remoteOrigin, mcpauth.Read)
	r := remoteRequest(t, token, "tools/call", "org_list", map[string]any{})
	r.Body = remoteBody{r.Body, func() { f.raw = []byte(`{}`) }}
	requestStatus(t, h, r, 401)
	if len(f.store.queries) != 0 {
		t.Fatal("request used a binding withdrawn while it was arriving")
	}
}

func TestRemoteMCPExamplePolicy(t *testing.T) {
	f := newMCPFixture(t)
	f.deps.Releases = &release.Service{}
	template, err := os.ReadFile("../../../docs/examples/mcp/remote.json")
	if err != nil {
		t.Fatal(err)
	}
	grant := f.store.token
	key, _ := pem.Decode([]byte(f.issuer.PublicKey))
	if key == nil {
		t.Fatal("invalid fixture signing key")
	}
	rendered := strings.NewReplacer(
		"<organization-uuid>", grant.Scope.OrganizationID.String(),
		"<grant-issuer-uuid>", work.ID(grant.Issuer).String(),
		"<ai-token-uuid>", grant.ID.String(),
		"<base64-DER>", base64.StdEncoding.EncodeToString(key.Bytes),
	).Replace(string(template))
	f.raw = []byte(rendered)
	h := f.routers(t).management
	token := f.issuer.Token(t, remoteOrigin, mcpauth.Read, func(header, claims map[string]any) {
		header["kid"] = "example-key-id"
		claims["sub"], claims["client_id"] = "person-42", "engineering-assistant"
	})
	out := requestStatus(t, h, remoteRequest(t, token, "tools/list", "", nil), 200)
	var reply struct {
		Result struct{ Tools []struct{ Name string } }
	}
	if err := json.Unmarshal(out.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range reply.Result.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"app_list", "app_status"}) {
		t.Fatalf("sample read tools intersected with the grant: %v", names)
	}
}

func TestRemoteMCPStatelessMethods(t *testing.T) {
	f := newMCPFixture(t)
	h := f.routers(t).management
	token := f.issuer.Token(t, remoteOrigin, mcpauth.Read)
	for _, name := range []string{"subscriptions/listen", "resources/read", "notifications/initialized", "initialize"} {
		requestStatus(t, h, remoteRequest(t, token, name, "", nil), 400)
	}
	r := remoteRequest(t, token, "tools/list", "", nil)
	r.Header.Set("Mcp-Name", "org_list")
	requestStatus(t, h, r, 400)
	r = remoteRequest(t, token, "tools/call", "org_list", map[string]any{})
	r.Header.Add("Mcp-Name", "org_list")
	requestStatus(t, h, r, 400)
	r = remoteRequest(t, token, "tools/call", "plan_apply", map[string]any{})
	out := requestStatus(t, h, r, 400)
	if !strings.Contains(out.Body.String(), "E-MCP-001") || strings.Contains(out.Body.String(), "plan_apply") {
		t.Errorf("unexpected unknown-tool error %s", out.Body.String())
	}
}

func TestRemoteMCPCurrentScopesAndRejections(t *testing.T) {
	f := newMCPFixture(t)
	h := f.routers(t).management
	read := f.issuer.Token(t, remoteOrigin, mcpauth.Read)
	plan := f.issuer.Token(t, remoteOrigin, mcpauth.Read+" "+mcpauth.Plan)
	list := func(token string, want ...string) {
		t.Helper()
		out := requestStatus(t, h, remoteRequest(t, token, "tools/list", "", nil), 200)
		var msg struct {
			Result struct{ Tools []struct{ Name string } }
		}
		if err := json.Unmarshal(out.Body.Bytes(), &msg); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range msg.Result.Tools {
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, want) {
			t.Fatalf("got %v, want %v", names, want)
		}
	}
	list(read, "app_list", "org_list", "org_show")
	denied := requestStatus(t, h, remoteRequest(t, read, "tools/call", "app_restart", map[string]any{}), 403)
	if !strings.Contains(denied.Header().Get("WWW-Authenticate"), "insufficient_scope") {
		t.Fatal("missing scope challenge")
	}
	f.store.token.Risk = model.RiskRead
	list(plan, "app_list", "org_list", "org_show")
	f.store.token.Risk = model.RiskSafe
	f.store.token.Toolsets = []string{"read"}
	list(plan, "app_list", "org_list", "org_show")
	f.store.token.Toolsets = []string{"read", "deploy"}
	f.store.token.Permissions = []string{"organizations:read", "releases:write"}
	list(plan, "app_restart", "org_list", "org_show")
	f.store.token.Scope.ProjectID = work.ID{9}
	list(plan, "app_restart")
	requestStatus(t, h, remoteRequest(t, plan, "tools/call", "app_restart", map[string]any{"stepUp": "synthetic"}), 400)
	if f.store.restarts != 0 || len(f.audit.rejected("remoteMCP")) < 2 {
		t.Fatal("invalid tool request was not rejected and audited")
	}
	f.store.limited = true
	requestStatus(t, h, remoteRequest(t, plan, "tools/list", "", nil), 429)
	f.store.limited = false
	f.store.token.IssuerRevoked = true
	requestStatus(t, h, remoteRequest(t, plan, "tools/list", "", nil), 401)
	f.store.token.IssuerRevoked = false
	f.store.token.Kind = identity.TokenCI
	requestStatus(t, h, remoteRequest(t, plan, "tools/list", "", nil), 401)
	f.store.token.Kind = identity.TokenAI
	f.raw = nil
	requestStatus(t, h, remoteRequest(t, plan, "tools/list", "", nil), 401)
}

func TestRemoteMCPCatalogChecksFullReleaseSurface(t *testing.T) {
	f := newMCPFixture(t)
	f.deps.Releases = &release.Service{}
	f.deps.PlanOperations = &release.PlanOperations{}
	f.deps.ReadOperation = func(context.Context, ports.Principal, model.ScopeRef, work.ID, work.ID) (OperationView, error) {
		return OperationView{}, nil
	}
	token := f.store.token
	f.raw = f.issuer.Config(t, token.Scope.OrganizationID.String(), work.ID(token.Issuer).String(), token.ID.String(),
		"listOrg", "getOrg", "listProject", "getProject", "listEnv", "getEnv", "listApp", "getApp",
		"listRevision", "getRevision", "listRelease", "getRelease", "getOperation", "getChangePlan",
		"planAppDeploy", "planAppRestart", "planAppScale", "planReleaseRollback")
	_ = f.routers(t)
}
