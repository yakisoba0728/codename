package mcp_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestLogResumeAfterLocalTruncation(t *testing.T) {
	gap := object{"kind": "gap", "cursor": "gap_0", "at": "2026-12-03T00:00:00Z", "reason": "spool-limit"}
	second := logRecord("entry_2", "다음")
	api := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != logPath || query.Has("from") {
			t.Errorf("로그 조회 경로 또는 시간 조건: %s", r.URL)
		}
		switch query.Get("cursor") {
		case "":
			// One byte remains, too little for the next UTF-8 rune.
			first := strings.Repeat("x", (16<<10)-1)
			if query.Get("limit") == "1" {
				first = "one"
			}
			writeREST(t, w, 200, "application/json", object{
				"items": []object{logRecord("entry_1", first), second}, "gaps": []object{gap},
				"cursor": "entry_2", "truncated": false,
			})
		case "entry_1":
			writeREST(t, w, 200, "application/json", object{
				"items": []object{second}, "cursor": "entry_2", "truncated": false,
			})
		default:
			t.Errorf("예상하지 않은 재개 커서: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	session := start(t, specJSON(t), api, nil)
	session.startSession()
	type logPage struct {
		Items []struct {
			Cursor string
			Entry  struct{ Text string }
		}
		Gaps      []object
		Cursor    string
		Truncated bool
	}
	for _, limit := range []int{100, 1} {
		args := logArgs()
		args["limit"] = limit
		var first, next logPage
		session.call("app_logs", args).toolResult(t).structured(t, &first)
		if !first.Truncated || first.Cursor != "entry_1" || len(first.Items) != 1 || first.Items[0].Cursor != first.Cursor ||
			len(first.Gaps) != 1 || first.Gaps[0]["cursor"] != "gap_0" {
			t.Fatalf("limit=%d 첫 페이지: 커서 %q, 로그 %d건, 누락 구간 %v", limit, first.Cursor, len(first.Items), first.Gaps)
		}
		args["cursor"] = first.Cursor
		session.call("app_logs", args).toolResult(t).structured(t, &next)
		if next.Truncated || next.Cursor != "entry_2" || len(next.Items) != 1 || next.Items[0].Entry.Text != "다음" || len(next.Gaps) != 0 {
			t.Fatalf("limit=%d 재개 결과: %+v", limit, next)
		}
	}
}
