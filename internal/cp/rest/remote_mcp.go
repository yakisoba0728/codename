package rest

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/google/jsonschema-go/jsonschema"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/codename-dev/codename/api/openapi"
	"github.com/codename-dev/codename/internal/cp/rest/mcpauth"
	"github.com/codename-dev/codename/internal/cp/rest/middleware"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/domain/policy"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	transport "github.com/codename-dev/codename/internal/transport/mcp"
)

var errRemoteMCP = errors.New("remote MCP requires private HTTPS management, identity, audit and registered tools")

type remoteMCP struct {
	service *strictServer
	origin  middleware.Origin
	auth    *mcpauth.Verifier
	routes  map[string]remoteRoute
	problem *jsonschema.Resolved
}

type remoteRoute struct {
	op    operation
	scope string
	serve http.Handler
	tool  transport.Tool
}

// This allowlist deliberately excludes apply, approval, interactive credentials,
// arbitrary spec input and every operation without an active management handler.
func (s *strictServer) remoteScope(op operation) string {
	switch op.id {
	case "getOperation":
		if s.deps.ReadOperation != nil {
			return mcpauth.Read
		}
	case "getOrg", "listOrg", "getProject", "listProject", "getEnv", "listEnv", "getApp", "listApp":
		if s.deps.HierarchyInstallation != (work.ID{}) && s.deps.HierarchyCursorKey != (work.Digest{}) {
			return mcpauth.Read
		}
	case "listRevision", "getRevision", "listRelease", "getRelease":
		return mcpauth.Read
	case "planAppScale":
		if s.deps.PlanOperations != nil && s.deps.HierarchyInstallation != (work.ID{}) {
			return mcpauth.Plan
		}
	case "planAppDeploy", "planAppRestart", "planReleaseRollback", "getChangePlan":
		return mcpauth.Plan
	}
	return ""
}

func (s *strictServer) registerRemoteMCP(mux *chi.Mux, origin middleware.Origin, routes map[string]remoteRoute) error {
	if !slices.Contains([]string{"local", "lan", "tailscale"}, s.config.AccessProfile) ||
		!slices.Contains([]string{"local", "edge", "tailscale"}, s.config.TLSTermination) ||
		s.deps.Identity == nil || s.deps.Identity.service == nil || s.deps.Identity.backend == nil || s.deps.RequestAudit == nil {
		return errRemoteMCP
	}
	spec, err := openapi.JSON()
	if err != nil {
		return err
	}
	tools, problem, err := transport.LoadCatalog(spec, []string{"read", "deploy"}, nil)
	if err != nil {
		return err
	}
	supported := make(map[string]string)
	for _, tool := range tools {
		route, ok := routes[tool.ID]
		if !ok {
			continue
		}
		if !route.matches(tool) {
			return errRemoteMCP
		}
		route.tool = tool
		routes[tool.ID], supported[tool.ID] = route, route.scope
	}
	if len(supported) != len(routes) {
		return errRemoteMCP
	}
	auth, err := mcpauth.New(s.config.ManagementOrigin, s.deps.RemoteMCP, supported)
	if err != nil {
		return err
	}
	m := &remoteMCP{s, origin, auth, routes, problem}
	mux.Handle(mcpauth.MetadataPath, m.boundary("getMCPResourceMetadata", http.HandlerFunc(auth.Metadata)))
	mux.Handle(mcpauth.Path, m.boundary("remoteMCP", auth.Require(http.HandlerFunc(m.serve))))
	return nil
}

func (route remoteRoute) matches(tool transport.Tool) bool {
	op := route.op
	rule, ok := policy.Lookup(model.Action(op.id))
	meta, _ := op.route.Operation.Extensions["x-codename-mcp"].(map[string]any)
	if !ok || op.surface != management || rule.Permission != op.policy || rule.Risk != model.Risk(tool.Risk) ||
		meta["exposure"] != "tool" || meta["name"] != tool.MCP.Name || !slices.Equal(rule.Toolsets, tool.MCP.Toolset) {
		return false
	}
	if tool.Risk == "read" {
		return op.route.Method == http.MethodGet && op.route.Operation.RequestBody == nil
	}
	return op.route.Method == http.MethodPost && op.route.Operation.RequestBody != nil &&
		route.scope == mcpauth.Plan && (rule.Risk == model.RiskSafe || rule.Risk == model.RiskChange)
}

type remoteFrame struct {
	Version string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	ID      json.RawMessage `json:"id"`
	Params  struct {
		Name string `json:"name"`
	} `json:"params"`
}

// Read one bounded frame before resolving the live delegation. A slow request
// cannot keep an old database grant alive while its body is arriving.
func readRemoteFrame(w http.ResponseWriter, r *http.Request) (remoteFrame, bool) {
	var frame remoteFrame
	if !singleHeader(r.Header, "Mcp-Protocol-Version", transport.ProtocolVersion) || len(r.Header.Values("Mcp-Session-Id")) != 0 {
		w.WriteHeader(http.StatusBadRequest)
		return frame, false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, transport.MaxInputFrame))
	if err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return frame, false
	}
	if jsonv2.Unmarshal(data, &frame) != nil || !frame.valid(r.Header) {
		w.WriteHeader(http.StatusBadRequest)
		return frame, false
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	return frame, true
}

func (frame remoteFrame) valid(header http.Header) bool {
	if frame.Version != "2.0" || len(frame.ID) == 0 || string(frame.ID) == "null" || !singleHeader(header, "Mcp-Method", frame.Method) {
		return false
	}
	switch frame.Method {
	case "tools/call":
		return frame.Params.Name != "" && singleHeader(header, "Mcp-Name", frame.Params.Name)
	case "server/discover", "tools/list", "ping":
		return frame.Params.Name == "" && len(header.Values("Mcp-Name")) == 0
	default:
		return false
	}
}

func (m *remoteMCP) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	frame, ok := readRemoteFrame(w, r)
	if !ok {
		return
	}
	access, ok := m.auth.FromContext(r.Context())
	if !ok {
		m.auth.Challenge(w, false)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithDeadline(r.Context(), access.ExpiresAt)
	defer cancel()
	_, peer := requestPeer(r)
	token, err := m.service.deps.Identity.service.AuthenticateRemoteAI(ctx, access.AI, peer)
	if err != nil {
		observeAuthFailure(ctx, err, "invalid")
		m.auth.Challenge(w, false)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	exchange := ctx.Value(remoteExchangeKey{}).(*remoteExchange)
	exchange.audit.ObserveOrganization(token.Scope.OrganizationID)
	observeCredential(ctx, token.Principal, token.Scope.OrganizationID)
	exchange.token = token
	active, needScope := m.available(access, token, frame)
	if needScope {
		m.auth.Challenge(w, true)
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if len(active) == 0 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if frame.Method == "tools/call" {
		exchange.audit.entry.Code = string(errcode.MCP001) // Cleared by dispatch to the authoritative REST action.
	}
	r = r.Clone(ctx)
	r.Header.Del("Authorization")
	server := m.server(ctx, r.RemoteAddr, exchange, access, active)
	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return server },
		&mcpsdk.StreamableHTTPOptions{
			Stateless: true, JSONResponse: true, PropagateRequestCancellation: true,
			MaxRequestBodyBytes: transport.MaxInputFrame,
			// The edge and Tailscale hop is loopback-only, with the exact
			// external Host and Origin already pinned by m.boundary. The
			// SDK's generic localhost-only Host check would reject that DNS name.
			DisableLocalhostProtection: m.service.config.TLSTermination != "local" && peer.IsLoopback(),
		})
	http.NewCrossOriginProtection().Handler(handler).ServeHTTP(w, r)
}

func (m *remoteMCP) available(access mcpauth.Access, token identity.AuthenticatedToken, frame remoteFrame) ([]remoteRoute, bool) {
	var active []remoteRoute
	hasPlans := false
	for _, id := range access.Operations {
		route, ok := m.routes[id]
		if !ok || !route.permitted(token) {
			continue
		}
		if route.scope == mcpauth.Plan && !access.CanPlan {
			if frame.Method == "tools/call" && frame.Params.Name == route.tool.MCP.Name {
				return nil, true
			}
			continue
		}
		hasPlans = hasPlans || route.op.route.Method == http.MethodPost
		active = append(active, route)
	}
	if !hasPlans {
		active = slices.DeleteFunc(active, func(route remoteRoute) bool { return route.op.id == "getChangePlan" })
	}
	return active, false
}

func (route remoteRoute) permitted(token identity.AuthenticatedToken) bool {
	switch route.op.id {
	case "listOrg", "getOrg", "listProject":
		if token.Scope.ProjectID != (work.ID{}) {
			return false
		}
	case "getProject", "listEnv":
		if token.Scope.EnvironmentID != (work.ID{}) {
			return false
		}
	}
	return mcpGranted(model.Action(route.op.id), token) && route.tool.Enabled(token.Toolsets)
}
