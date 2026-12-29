package mcp

import (
	"bytes"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestToolMetadataMatchesRisk(t *testing.T) {
	tools, _, err := LoadCatalog(bytes.NewReader(testSpec(t)), knownSets, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Tool{}
	for _, tl := range tools {
		byName[tl.MCP.Name] = tl
	}
	const planned = "Creates a ChangePlan only (risk: %s); nothing changes until plan_apply is called with this plan's ID and digest."
	const approval = " Applying requires a human's action MFA approval in the CLI."
	yes, no := true, false
	for _, test := range []struct {
		name, trailer string
		hints         mcpsdk.ToolAnnotations
	}{
		{"org_show", "Read-only.", mcpsdk.ToolAnnotations{Title: "Org show", ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: &no, OpenWorldHint: &no}},
		{"app_restart", strings.Replace(planned, "%s", "safe", 1), mcpsdk.ToolAnnotations{Title: "App restart", DestructiveHint: &no, OpenWorldHint: &no}},
		{"app_deploy", strings.Replace(planned, "%s", "change", 1), mcpsdk.ToolAnnotations{Title: "App deploy", DestructiveHint: &no, OpenWorldHint: &no}},
		{"secret_set", strings.Replace(planned, "%s", "sensitive", 1) + approval, mcpsdk.ToolAnnotations{Title: "Secret set", DestructiveHint: &no, OpenWorldHint: &no}},
		{"app_delete", strings.Replace(planned, "%s", "destructive", 1) + approval, mcpsdk.ToolAnnotations{Title: "App delete", DestructiveHint: &yes, OpenWorldHint: &no}},
		{"plan_apply", applyTrailer, mcpsdk.ToolAnnotations{Title: "Plan apply", DestructiveHint: &yes, OpenWorldHint: &no}},
	} {
		tl, ok := byName[test.name]
		if !ok {
			t.Fatalf("%s: tool missing", test.name)
		}
		if got := tl.description(); got != test.trailer {
			t.Errorf("%s description = %q, want %q (test spec has no summary)", test.name, got, test.trailer)
		}
		got := tl.annotations()
		if got.Title != test.hints.Title || got.ReadOnlyHint != test.hints.ReadOnlyHint || got.IdempotentHint != test.hints.IdempotentHint ||
			*got.DestructiveHint != *test.hints.DestructiveHint || *got.OpenWorldHint != *test.hints.OpenWorldHint {
			t.Errorf("%s annotations = %+v, want %+v", test.name, got, test.hints)
		}
	}
}

func TestDescriptionIsSummaryPlusStaticTrailer(t *testing.T) {
	read := Tool{operation: operation{ID: "listApps", Summary: "앱 목록을 조회한다.", Risk: "read"}}
	if got, want := read.description(), "앱 목록을 조회한다. Read-only."; got != want {
		t.Errorf("description = %q, want %q", got, want)
	}
	operation := Tool{operation: operation{ID: "getOperation", Summary: "권한이 있는 작업의 정식 조회 주소다.", Risk: "read"}}
	if got := operation.description(); strings.Contains(got, "주소") {
		t.Errorf("operation_show still describes a URL: %q", got)
	}
}
