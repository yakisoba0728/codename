package observability_test

import (
	"context"
	"io"
	"testing"
	"time"

	obs "github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/ports"
)

type logHistory []ports.StreamEntry

func (logHistory) CheckLogSelection(context.Context, ports.StreamTarget) error { return nil }

func (h logHistory) Bounds(context.Context, ports.StreamFilter) (ports.StreamBounds, error) {
	return ports.StreamBounds{Head: h[len(h)-1].Position}, nil
}

func (h logHistory) NextStreamEntry(_ context.Context, _ ports.StreamFilter, after, through uint64) (ports.StreamEntry, error) {
	for _, entry := range h {
		if entry.Position > after && entry.Position <= through {
			return entry, nil
		}
	}
	return ports.StreamEntry{}, io.EOF
}

func TestLogGapCursorAtPageBoundary(t *testing.T) {
	for stored, want := range map[string]string{
		"spool-limit":     "spool-limit",
		"retention":       "retention",
		"storage-failure": "upstream-gap",
		"unknown":         "upstream-gap",
	} {
		t.Run(stored, func(t *testing.T) {
			req := request(t)
			req.Limit = 1
			at := now.Add(-time.Second)
			source := obs.HistorySource{StreamHistory: logHistory{
				{Position: 2, Target: req.Target, At: at, GapReason: stored},
				{Position: 3, Target: req.Target, At: at, LogKind: "runtime", SafeText: "after gap"},
			}}
			svc, _, _ := service(t, source, allow)
			first := collect(t, svc, req)
			if len(first) != 2 || first[0]["kind"] != "gap" || first[0]["reason"] != want {
				t.Fatalf("gap page = %+v", first)
			}
			assertEnd(t, first[1], "limit")
			req.Cursor = cursor(t, first[1])
			if req.Cursor != cursor(t, first[0]) {
				t.Fatal("page did not end at the gap cursor")
			}

			last := collect(t, svc, req)
			if len(last) != 2 || last[0]["kind"] != "log" || last[0]["entry"].(map[string]any)["text"] != "after gap" {
				t.Fatalf("resumed page = %+v", last)
			}
			assertEnd(t, last[1], "complete")
			if cursor(t, last[1]) != cursor(t, last[0]) {
				t.Fatal("page did not end at the log cursor")
			}
			req.Cursor = cursor(t, last[1])
			assertEmptyResume(t, svc, req)
		})
	}
}

func assertEmptyResume(t *testing.T, svc *obs.Service, req obs.Request) {
	t.Helper()
	empty := collect(t, svc, req)
	if len(empty) != 1 {
		t.Fatalf("replayed data after the final cursor: %+v", empty)
	}
	assertEnd(t, empty[0], "complete")
	if cursor(t, empty[0]) != req.Cursor {
		t.Fatal("empty resume lost the last committed position")
	}
}

func TestResumedHistoryKeepsCursorAcrossTemporaryFailure(t *testing.T) {
	req := request(t)
	req.Limit = 1
	src := &history{bounds: obs.Bounds{Head: 2}, items: []obs.Item{
		logItem(t, 1, req.Target, "first"), logItem(t, 2, req.Target, "second"),
	}}
	svc, _, _ := service(t, src, allow)
	req.Cursor = cursor(t, collect(t, svc, req)[0])
	src.next = func(context.Context, obs.Filter, uint64, uint64) (obs.Item, error) {
		return obs.Item{}, obs.ErrSource
	}
	interrupted := collect(t, svc, req)
	if len(interrupted) != 1 || cursor(t, interrupted[0]) != req.Cursor {
		t.Fatalf("interrupted resume = %+v", interrupted)
	}
	assertEnd(t, interrupted[0], "unavailable")
	src.next = nil
	req.Cursor = cursor(t, interrupted[0])
	retry := collect(t, svc, req)
	if len(retry) != 2 || retry[0]["entry"].(map[string]any)["text"] != "second" {
		t.Fatalf("retry replayed or skipped history: %+v", retry)
	}
}
