package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/codename-dev/codename/internal/platform/errcode"
)

const (
	ProtocolVersion = "2026-07-28"
	MaxInputFrame   = 128 << 10
	Timeout         = 15 * time.Second
	MaxTextBudget   = 64 << 10
	MaxAPIResponse  = 1 << 20
)

var (
	ErrInvalidInput = errors.New(string(errcode.MCP001))
	ErrTransport    = errors.New(string(errcode.MCP002))
)

// Invoke receives only the arguments that passed the OpenAPI tool schema.
type Invoke func(context.Context, json.RawMessage, map[string]any) (Response, error)

type Response struct {
	Status int
	Media  string
	Body   []byte
}

func ReadResponse(status int, contentType string, body io.ReadCloser) (Response, error) {
	defer func() { _ = body.Close() }()
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return Response{}, err
	}
	data, err := io.ReadAll(io.LimitReader(body, MaxAPIResponse+1))
	if err != nil {
		return Response{}, err
	}
	if len(data) > MaxAPIResponse {
		return Response{}, errors.New("REST response exceeds the MCP byte limit")
	}
	return Response{status, media, data}, nil
}

func NewServer(capabilities *mcpsdk.ServerCapabilities) *mcpsdk.Server {
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "codename", Version: "0.1.0"},
		&mcpsdk.ServerOptions{SupportedProtocolVersions: []string{ProtocolVersion}, Capabilities: capabilities})
	server.AddReceivingMiddleware(sanitizeToolErrors)
	return server
}

type HandlerOptions struct {
	Problem    *jsonschema.Resolved
	TextBudget int
	PlanOnly   bool
	Call       Invoke
}

func (t Tool) Register(ctx context.Context, server *mcpsdk.Server, options HandlerOptions) {
	t.textLimit = options.TextBudget
	description := t.description()
	if options.PlanOnly && t.Risk != "read" {
		description = strings.TrimSpace(t.Summary + " Creates a ChangePlan for review. Approval and apply are unavailable on this transport.")
	}
	server.AddTool(&mcpsdk.Tool{
		Name:         t.MCP.Name,
		Title:        t.title(),
		Description:  description,
		InputSchema:  t.input.Schema(),
		OutputSchema: t.output.Schema(),
		Annotations:  t.annotations(),
	}, t.handler(ctx, options.Call, options.Problem))
}

func sanitizeToolErrors(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
		result, err := next(ctx, method, req)
		var rpcErr *jsonrpc.Error
		if method == "tools/call" && errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeInvalidParams {
			return nil, invalidParams()
		}
		return result, err
	}
}

func invalidParams() *jsonrpc.Error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: ErrInvalidInput.Error()}
}

func internalError() *jsonrpc.Error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: ErrTransport.Error()}
}

func (t Tool) handler(session context.Context, call Invoke, problem *jsonschema.Resolved) mcpsdk.ToolHandler {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		if ctx.Err() != nil || session.Err() != nil {
			return nil, internalError()
		}
		raw := req.Params.Arguments
		if len(raw) == 0 {
			raw = json.RawMessage("{}")
		}
		args := decodeObject(raw)
		if args == nil || !validSchema(t.input, args) || t.ID == "getAppLogs" && !validLogWindow(args) {
			return nil, invalidParams()
		}
		ctx, cancel := context.WithTimeout(ctx, Timeout)
		defer cancel()
		// The SDK detaches stdio requests from Run's context and waits for
		// active handlers on shutdown. Keep peer cancellation and link both.
		stop := context.AfterFunc(session, cancel)
		defer stop()
		if ctx.Err() != nil || session.Err() != nil {
			return nil, internalError()
		}
		response, err := call(ctx, raw, args)
		if errors.Is(err, ErrInvalidInput) {
			return nil, invalidParams()
		}
		if err != nil {
			return nil, internalError()
		}
		return t.result(response, args, problem)
	}
}
