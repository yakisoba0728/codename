package cli

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/codename-dev/codename/internal/platform/errcode"
)

var dottedAction = regexp.MustCompile(`^[a-z][A-Za-z0-9]*(\.[A-Za-z][A-Za-z0-9_-]*)+$`)

// The API's action query accepts operation IDs but not domain events such
// as agent.revoke. Keep the original scope, time range and page boundaries
// for those events. Never send a filter the server cannot parse.
func auditActionFilter(params map[string]any) (string, error) {
	action, _ := params["action"].(string)
	if !strings.Contains(action, ".") {
		return "", nil
	}
	if len(action) > 64 || !dottedAction.MatchString(action) {
		return "", issue(errcode.CLI001, "invalid", "--action")
	}
	delete(params, "action")
	return action, nil
}

func filterAuditPage(data []byte, action string) ([]byte, error) {
	// Retain the original event fields, including fields unknown to this CLI.
	var page struct {
		Items         []json.RawMessage `json:"items"`
		NextPageToken string            `json:"nextPageToken,omitempty"`
	}
	invalid := issue(errcode.PLATFORM001, "response", "")
	if json.Unmarshal(data, &page) != nil || page.Items == nil ||
		(page.NextPageToken != "" && !validCursor(page.NextPageToken)) {
		return nil, invalid
	}
	kept := page.Items[:0]
	for _, row := range page.Items {
		var event struct {
			Action string `json:"action"`
		}
		if json.Unmarshal(row, &event) != nil || event.Action == "" {
			return nil, invalid
		}
		if event.Action == action {
			kept = append(kept, row)
		}
	}
	page.Items = kept
	return json.Marshal(page)
}
