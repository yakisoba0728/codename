package mcp

import (
	"encoding/json"
	"time"

	openapi "github.com/codename-dev/codename/internal/gen/openapi/client"
)

// Check explicit bounds only. The server supplies and anchors omitted bounds
// so a later page can resume without consulting this process's clock.
func validLogWindow(args object) bool {
	var from, until time.Time
	for name, dst := range map[string]*time.Time{"from": &from, "until": &until} {
		if value, present := args[name]; present {
			text, _ := value.(string)
			at, err := time.Parse(time.RFC3339, text)
			if err != nil || at.IsZero() || at.UTC().Year() < 1 || at.UTC().Year() > 9999 {
				return false
			}
			*dst = at
		}
	}
	return from.IsZero() || until.IsZero() || from.Before(until) && until.Sub(from) <= 24*time.Hour
}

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
	} else if payload["cursor"] != nil {
		return advancingLogPage(payload, args)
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
	return advancingLogPage(payload, args)
}

func advancingLogPage(page, args object) bool {
	// An empty final page can echo the accepted cursor. A truncated page
	// must give the caller a distinct position or it will loop forever.
	if page["truncated"] != true {
		return true
	}
	next, _ := page["cursor"].(string)
	return next != "" && next != args["cursor"]
}
