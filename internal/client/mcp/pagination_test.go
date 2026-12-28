package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	openapi "github.com/codename-dev/codename/internal/gen/openapi/client"
)

func TestLogCursorFallbackAndNoProgress(t *testing.T) {
	const item = `{"cursor":"row","entry":{"text":"한글","source":"build","truncated":false,"untrusted":true}}`
	for _, tc := range []struct {
		body, resume, want string
		valid              bool
	}{
		{`{"items":[` + item + `],"truncated":false}`, "", "row", true},
		{`{"items":[],"gaps":[{"cursor":"gap"}],"truncated":false}`, "", "gap", true},
		{`{"items":[],"truncated":false,"cursor":"last"}`, "last", "last", true},
		{`{"items":[],"truncated":true}`, "", "", false},
		{`{"items":[],"truncated":true,"cursor":"last"}`, "last", "", false},
		{`{"items":[` + item + `],"truncated":true}`, "row", "", false},
		{`{"items":[` + item + `],"truncated":false,"cursor":"upstream"}`, "prior", "upstream", true},
	} {
		page := decodeObject([]byte(tc.body))
		budget := textBudget{remaining: 100}
		if ok := budget.projectLogPage(page, object{"cursor": tc.resume}); ok != tc.valid || ok && page["cursor"] != tc.want {
			t.Fatalf("resume %q with %s: valid=%t, cursor=%v", tc.resume, tc.body, ok, page["cursor"])
		}
	}
}

func TestLogWindowValidationBeforeREST(t *testing.T) {
	schema, err := document{}.compile(object{"type": "object"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	logs := tool{operation: operation{ID: "getAppLogs", Risk: "read"}, input: schema, output: schema, status: 200,
		call: func(_ context.Context, _ *openapi.ClientWithResponses, _ json.RawMessage) (apiResponse, error) {
			calls++
			return apiResponse{200, jsonMedia, []byte(`{"items":[],"truncated":false}`)}, nil
		}}
	handler := logs.handler(t.Context(), nil, nil, planScope{})
	req := &mcpsdk.CallToolRequest{Params: &mcpsdk.CallToolParamsRaw{}}
	for _, raw := range []string{
		`{"from":"not-a-timestamp"}`,
		`{"until":"0001-01-01T00:00:00Z"}`,
		`{"from":"2026-12-01T09:00:00+09:00","until":"2026-12-01T00:00:00Z"}`,
		`{"from":"2026-12-01T00:00:00Z","until":"2026-12-02T00:00:01Z"}`,
	} {
		req.Params.Arguments = []byte(raw)
		requireRPC(t, handler, req, jsonrpc.CodeInvalidParams)
	}
	if calls != 0 {
		t.Fatalf("sent %d invalid log requests", calls)
	}
	for _, raw := range []string{
		`{"cursor":"next"}`,
		`{"until":"2026-12-01T00:00:00Z"}`,
		`{"from":"2026-12-01T09:00:00+09:00","until":"2026-12-02T00:00:00Z"}`,
	} {
		req.Params.Arguments = []byte(raw)
		if _, err := handler(t.Context(), req); err != nil {
			t.Fatalf("rejected %s: %v", raw, err)
		}
	}
	if calls != 3 || !strings.Contains(logs.description(), "cursor") {
		t.Fatalf("unexpected log contract: calls=%d %s", calls, logs.description())
	}
}

func TestListResultRejectsUnchangedPageToken(t *testing.T) {
	schema, err := document{}.compile(object{"type": "object", "properties": object{"pageToken": object{"type": "string"}}})
	if err != nil {
		t.Fatal(err)
	}
	list := tool{operation: operation{ID: "listApp", Risk: "read"}, input: schema, output: schema, status: 200}
	response := apiResponse{200, jsonMedia, []byte(`{"items":[],"nextPageToken":"same"}`)}
	if _, err := list.result(response, object{"pageToken": "same"}, nil); err == nil {
		t.Fatal("non-advancing page accepted")
	}
	if _, err := list.result(response, object{"pageToken": "prior"}, nil); err != nil || !strings.Contains(list.description(), "nextPageToken") {
		t.Fatalf("advancing page rejected or missing continuation instructions: %v", err)
	}
}
