package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/client/rest"
	openapi "github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	transport "github.com/codename-dev/codename/internal/transport/mcp"
)

type toolGrant struct {
	sets       []string
	operations map[string]bool
}

func fetchToolGrant(ctx context.Context, api *openapi.ClientWithResponses) (toolGrant, error) {
	ctx, cancel := context.WithTimeout(ctx, transport.Timeout)
	defer cancel()
	response, err := rest.MCPToolGrant(ctx, api)
	if err != nil {
		return toolGrant{}, errTransport
	}
	defer func() { _ = response.Body.Close() }()
	sets := strings.Split(response.Header.Get("Codename-MCP-Toolsets"), ",")
	if response.StatusCode != rest.MCPMetadataStatus || slices.ContainsFunc(sets, func(set string) bool {
		return !transport.KnownSet(set)
	}) {
		return toolGrant{}, errTransport
	}
	operations := map[string]bool{}
	for action := range strings.SplitSeq(response.Header.Get("Codename-MCP-Operations"), ",") {
		operations[action] = true
	}
	return toolGrant{sets: sets, operations: operations}, nil
}

type planScope struct {
	origins map[string]bool
	read    bool
}

func (scope planScope) check(ctx context.Context, api *openapi.ClientWithResponses, args map[string]any,
	readOnly bool) (*apiResponse, error) {
	value, usesPlan := args["planId"]
	// The shared read toolset can review plans from any origin the API allows.
	if !usesPlan || (readOnly && scope.read) {
		return nil, nil
	}
	raw, _ := value.(string)
	plan, err := work.ParseID(raw)
	if err != nil {
		return nil, errInvalidInput
	}
	response, err := rest.MCPPlanOrigin(ctx, api, openapi.PlanId(plan))
	if err != nil {
		return nil, errTransport
	}
	if response.StatusCode != rest.MCPMetadataStatus {
		failure, err := readResponse(response.StatusCode, response.Header.Get("Content-Type"), response.Body)
		if err != nil || response.StatusCode < 400 || failure.Media != "application/problem+json" {
			return nil, errTransport
		}
		return &failure, nil
	}
	_ = response.Body.Close()
	if scope.origins[response.Header.Get("Codename-MCP-Original-Operation")] {
		return nil, nil
	}
	denied, err := errcode.ToProblem(errcode.AI002, response.Header.Get(rest.RequestIDHeader))
	if err != nil {
		return nil, errTransport
	}
	body, err := json.Marshal(denied)
	if err != nil {
		return nil, errTransport
	}
	return &apiResponse{Status: denied.Status, Media: "application/problem+json", Body: body}, nil
}
