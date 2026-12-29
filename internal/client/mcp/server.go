package mcp

import (
	"context"
	"encoding/json"
	"io"
	"slices"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	openapi "github.com/codename-dev/codename/internal/gen/openapi/client"
	transport "github.com/codename-dev/codename/internal/transport/mcp"
)

const MaxTextBudget = transport.MaxTextBudget

var (
	errInvalidInput = transport.ErrInvalidInput
	errTransport    = transport.ErrTransport
)

// ServeStdio runs one MCP session from an OpenAPI 3.1 JSON document.
// CLI wiring supplies the scoped AI client with JSON response negotiation.
func ServeStdio(ctx context.Context, spec io.Reader, api *openapi.ClientWithResponses, toolsets []string) error {
	return ServeStdioWithBudget(ctx, spec, api, toolsets, transport.DefaultTextBudget)
}

func ServeStdioWithBudget(ctx context.Context, spec io.Reader, api *openapi.ClientWithResponses, toolsets []string, budget int) error {
	if api == nil || api.ClientInterface == nil || budget < 1 || budget > MaxTextBudget {
		return errTransport
	}
	server, err := newServer(ctx, spec, api, toolsets, budget)
	if err != nil {
		return err
	}
	if err := server.Run(ctx, &mcpsdk.StdioTransport{MaxLineLength: transport.MaxInputFrame}); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errTransport
	}
	return nil
}

func newServer(ctx context.Context, spec io.Reader, api *openapi.ClientWithResponses, toolsets []string, budget int) (*mcpsdk.Server, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	registered := make(map[string]bool, len(bindings))
	for action, call := range bindings {
		registered[action] = call != nil
	}
	tools, problemSchema, err := transport.LoadCatalog(spec, toolsets, registered)
	if err != nil {
		return nil, err
	}
	grant, err := fetchToolGrant(ctx, api)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	active, scope := grantedTools(tools, grant, toolsets)
	server := transport.NewServer(nil)
	for _, t := range active {
		if t.ID == transport.ApplyID && len(scope.origins) == 0 {
			continue
		}
		t.Register(ctx, server, transport.HandlerOptions{
			Problem: problemSchema, TextBudget: budget,
			Call: func(ctx context.Context, raw json.RawMessage, args map[string]any) (apiResponse, error) {
				if failure, err := scope.check(ctx, api, args, t.Risk == "read"); err != nil {
					return apiResponse{}, err
				} else if failure != nil {
					return *failure, nil
				}
				if ctx.Err() != nil {
					return apiResponse{}, errTransport
				}
				return bindings[t.ID](ctx, api, raw)
			},
		})
	}
	return server, nil
}

func grantedTools(tools []transport.Tool, grant toolGrant, toolsets []string) ([]transport.Tool, planScope) {
	if len(toolsets) == 0 {
		toolsets = transport.DefaultSets()
	}
	sets := slices.DeleteFunc(grant.sets, func(set string) bool { return !slices.Contains(toolsets, set) })
	var active []transport.Tool
	origins := map[string]bool{}
	for _, t := range tools {
		if grant.operations[t.ID] && t.Enabled(sets) {
			active = append(active, t)
			if t.Risk != "read" && t.ID != transport.ApplyID {
				origins[t.ID] = true
			}
		}
	}
	scope := planScope{origins: origins, read: slices.Contains(sets, "read")}
	return active, scope
}
