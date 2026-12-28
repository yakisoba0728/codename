package mcp

import (
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	readTrailer    = "Read-only."
	planTrailer    = "Creates a ChangePlan only (risk: %s); nothing changes until plan_apply is called with this plan's ID and digest."
	approvalSuffix = " Applying requires a human's action MFA approval in the CLI."
	applyTrailer   = "Applies a reviewed ChangePlan and fails if the plan digest does not match. Sensitive or destructive plans require a human's action MFA approval in the CLI."
	applyID        = "applyChangePlan"
)

// summaryOverrides replace OpenAPI summaries that describe the endpoint rather than the tool.
var summaryOverrides = map[string]string{
	"getOperation": "권한이 있는 작업의 상태와 결과를 조회한다.",
	"getAppLogs":   "앱 로그 한 페이지를 JSON으로 조회한다. 기본 100건, 최대 200건이며 명시한 시간 범위는 최대 24시간이다. 다음 페이지는 다른 조건을 그대로 두고 cursor만 갱신한다. 처음에 from을 생략했다면 계속 생략한다.",
}

// description is static: the OpenAPI summary plus a trailer derived from the risk class.
func (t tool) description() string {
	summary := t.Summary
	if override, ok := summaryOverrides[t.ID]; ok {
		summary = override
	}
	if t.input != nil && t.input.Schema().Properties["pageToken"] != nil {
		summary += " Pass nextPageToken as pageToken with the same filters to continue."
	}
	return strings.TrimSpace(summary + " " + t.trailer())
}

func (t tool) trailer() string {
	switch {
	case t.ID == applyID:
		return applyTrailer
	case t.Risk == "read":
		return readTrailer
	}
	trailer := strings.Replace(planTrailer, "%s", t.Risk, 1)
	if t.Risk == "sensitive" || t.Risk == "destructive" {
		trailer += approvalSuffix
	}
	return trailer
}

func (t tool) title() string {
	words := strings.ReplaceAll(t.MCP.Name, "_", " ")
	return strings.ToUpper(words[:1]) + words[1:]
}

// annotations are hints only; the management API still enforces every approval.
func (t tool) annotations() *mcpsdk.ToolAnnotations {
	read := t.Risk == "read"
	return &mcpsdk.ToolAnnotations{
		Title:           t.title(),
		ReadOnlyHint:    read,
		DestructiveHint: new(t.Risk == "destructive" || t.ID == applyID),
		IdempotentHint:  read,
		OpenWorldHint:   new(false),
	}
}
