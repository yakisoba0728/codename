//go:build unix

package bootstrap

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAuditDomainEventPages(t *testing.T) {
	f := newLoginFixture(t, loginResponse, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != nodePath+"/audit" || r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+loginToken {
			t.Error("wrong audit scope")
		}
		q := r.URL.Query()
		if q.Get("action") == "applyChangePlan" {
			_, _ = io.WriteString(w, `{"items":[{"action":"applyChangePlan","planRef":"reviewed"}]}`)
			return
		}
		if q.Has("action") || q.Get("pageSize") != "2" || q.Get("from") != "2026-01-01T00:00:00Z" {
			t.Error("dotted action reached the API or displaced the requested range")
		}
		switch q.Get("pageToken") {
		case "":
			_, _ = io.WriteString(w, `{"items":[{"action":"agent.revoke.requested"},{"action":"planAgentRevoke"}],"nextPageToken":"cursor_2"}`)
		case "cursor_2":
			_, _ = io.WriteString(w, `{"items":[{"action":"agent.revoke","result":"allowed","requestId":"trace","extra":7},{"action":"unrelated"}]}`)
		case "bad":
			_, _ = io.WriteString(w, `{"items":[{"result":"allowed"}]}`)
		default:
			t.Error("unexpected cursor")
		}
	}))
	f.run(0, loginJSON, "login", "--context", "team", "--from-stdin", "--non-interactive")
	clear(f.env)
	args := []string{"audit", "list", "--org-id", org, "--action", "agent.revoke", "--page-size", "2", "--from", "2026-01-01T00:00:00Z"}
	if first := f.run(0, "", args...); !strings.Contains(first, `"items":[]`) || !strings.Contains(first, "cursor_2") {
		t.Fatal("empty filtered page lost its cursor")
	}
	second := f.run(0, "", append(args, "--page-token", "cursor_2")...)
	if !strings.Contains(second, "agent.revoke") || !strings.Contains(second, `"extra":7`) ||
		!strings.Contains(second, "trace") || strings.Contains(second, "unrelated") {
		t.Fatal("incorrect event selection or lost metadata")
	}
	f.run(9, "", append(args, "--page-token", "bad")...)
	if !strings.Contains(f.run(0, "", "audit", "list", "--org-id", org, "--action", "applyChangePlan"), "reviewed") {
		t.Fatal("ordinary operation filter was not forwarded")
	}
	before := f.requests.Load()
	for _, invalid := range []string{"agent.*", ".agent", "agent..revoke", "agent." + strings.Repeat("a", 59)} {
		f.run(2, "", append(args, "--action", invalid)...)
	}
	if f.requests.Load() != before {
		t.Fatal("invalid local event filter reached the API")
	}
}
