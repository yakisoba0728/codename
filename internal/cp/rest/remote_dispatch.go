package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/codename-dev/codename/internal/cp/rest/mcpauth"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	transport "github.com/codename-dev/codename/internal/transport/mcp"
)

// A dispatch is private to this process and this one operation. Headers, OAuth
// credentials, cookies and client-supplied URLs never enter the REST request.
type remoteCallKey struct{}
type remoteCall struct {
	action    string
	token     identity.AuthenticatedToken
	origins   map[model.Action]bool
	expiresAt time.Time
}

func remoteInvocation(ctx context.Context) (remoteCall, bool) {
	call, ok := ctx.Value(remoteCallKey{}).(remoteCall)
	return call, ok
}

func (c remoteCall) permits(id string) bool {
	return c.action == id && time.Now().Before(c.expiresAt) && c.token.Kind == identity.TokenAI &&
		c.token.Principal.Kind() == model.SubjectAutomation && mcpGranted(model.Action(id), c.token)
}

func (m *remoteMCP) server(ctx context.Context, peer string, exchange *remoteExchange,
	access mcpauth.Access, active []remoteRoute) *mcpsdk.Server {
	server := transport.NewServer(&mcpsdk.ServerCapabilities{Tools: &mcpsdk.ToolCapabilities{}})
	origins := make(map[model.Action]bool)
	for _, route := range active {
		if route.op.route.Method == http.MethodPost {
			origins[model.Action(route.op.id)] = true
		}
	}
	requestID := ports.RequestIDFromContext(ctx)
	for _, route := range active {
		call := remoteCall{action: route.op.id, token: exchange.token, origins: origins, expiresAt: access.ExpiresAt}
		route.tool.Register(ctx, server, transport.HandlerOptions{
			Problem: m.problem, TextBudget: transport.DefaultTextBudget, PlanOnly: true,
			Call: func(ctx context.Context, _ json.RawMessage, args map[string]any) (transport.Response, error) {
				if ctx.Err() != nil || !call.permits(route.op.id) {
					return transport.Response{}, transport.ErrTransport
				}
				ctx = ports.WithRequestID(ctx, requestID)
				ctx = context.WithValue(ctx, remoteCallKey{}, call)
				req, err := route.request(ctx, args)
				if err != nil {
					return transport.Response{}, err
				}
				defer func() { _ = req.Body.Close() }()
				req.RemoteAddr = peer
				req.Host = strings.TrimPrefix(m.service.config.ManagementOrigin, "https://")
				if !exchange.dispatched.CompareAndSwap(false, true) {
					return transport.Response{}, transport.ErrTransport
				}
				out := newRemoteBuffer(transport.MaxAPIResponse)
				route.serve.ServeHTTP(out, req)
				if out.overflow {
					return transport.Response{}, transport.ErrTransport
				}
				return transport.ReadResponse(out.status, out.Header().Get("Content-Type"), io.NopCloser(&out.body))
			},
		})
	}
	return server
}

// Only the fixed generated handler is invoked. The URL here is a relative
// representation of that operation, used for auditing and request validation.
func (route remoteRoute) request(ctx context.Context, args map[string]any) (*http.Request, error) {
	path := route.op.route.Path
	params := chi.NewRouteContext()
	query := make(url.Values)
	var body []byte
	var key string
	for name, value := range args {
		switch name {
		case "orgId", "projectId", "environmentId", "appId", "releaseId", "revisionId", "operationId", "planId":
			id, _ := value.(string)
			marker := "{" + name + "}"
			if _, err := work.ParseID(id); err != nil || !strings.Contains(path, marker) {
				return nil, transport.ErrInvalidInput
			}
			params.URLParams.Add(name, id)
			path = strings.Replace(path, marker, id, 1)
		case "pageSize":
			size, ok := value.(json.Number)
			if !ok {
				return nil, transport.ErrInvalidInput
			}
			query.Set(name, size.String())
		case "pageToken":
			token, ok := value.(string)
			if !ok {
				return nil, transport.ErrInvalidInput
			}
			query.Set(name, token)
		case "Idempotency-Key":
			key, _ = value.(string)
		case "body":
			var err error
			body, err = json.Marshal(value)
			if err != nil {
				return nil, transport.ErrInvalidInput
			}
		default:
			return nil, transport.ErrInvalidInput
		}
	}
	ctx = context.WithValue(ctx, chi.RouteCtxKey, params)
	return route.buildRequest(ctx, path, query, key, body)
}

func (route remoteRoute) buildRequest(ctx context.Context, path string, query url.Values, key string, body []byte) (*http.Request, error) {
	if strings.ContainsAny(path, "{}") || !strings.HasPrefix(path, "/api/v1/") ||
		route.op.route.Method == http.MethodPost && (key == "" || len(body) == 0) {
		return nil, transport.ErrInvalidInput
	}
	target := url.URL{Path: path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, route.op.route.Method, target.RequestURI(), bytes.NewReader(body))
	if err != nil {
		return nil, transport.ErrInvalidInput
	}
	req.RequestURI = target.RequestURI()
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
	}
	return req, nil
}
