package mcp

import (
	"encoding/json"

	openapi "github.com/codename-dev/codename/internal/gen/openapi/client"
)

const (
	defaultLogLimit = 100
	maxLogLimit     = 200
)

func logDefaults(params *openapi.GetAppLogsParams) *openapi.GetAppLogsParams {
	if params.Limit == nil {
		params.Limit = new(defaultLogLimit)
	}
	// The server anchors its default time window in the cursor. Supplying a
	// client timestamp only on page one changes the binding on resume.
	return params
}

func logLimit(args object) int {
	if n, ok := args["limit"].(json.Number); ok {
		if count, err := n.Int64(); err == nil && count >= 1 && count <= maxLogLimit {
			return int(count)
		}
	}
	return defaultLogLimit
}

func (budget *textBudget) projectLogPage(payload, args object) bool {
	items, ok := payload["items"].([]any)
	if !ok {
		return false
	}
	limit := min(logLimit(args), len(items))
	for i, item := range items[:limit] {
		row, _ := item.(object)
		entry, _ := row["entry"].(object)
		if !isUntrusted(entry) {
			return false
		}
		text := entry["text"].(string)
		if budget.projectBlock(entry) {
			payload["truncated"] = true
		}
		// A nonempty record with no room for even its first rune belongs
		// on the next page. Always advance by at least one record.
		if i > 0 && text != "" && entry["text"] == "" {
			limit = i
			break
		}
	}
	if limit < len(items) {
		// Gap cursors are opaque and may precede the last retained record.
		// Keep the upstream notices so resuming here cannot skip one silently.
		payload["items"] = items[:limit]
		payload["truncated"] = true
	} else if payload["truncated"] != true || payload["cursor"] != nil {
		return true
	}
	// The page cursor is optional in REST, but each log and gap has one.
	records := items[:limit]
	if len(records) == 0 {
		records, _ = payload["gaps"].([]any)
	}
	if len(records) > 0 {
		last, _ := records[len(records)-1].(object)
		cursor, ok := last["cursor"].(string)
		if !ok || cursor == "" {
			return false
		}
		payload["cursor"] = cursor
	}
	return true
}
