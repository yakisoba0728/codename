package postgres

import (
	"strings"
	"testing"
	"time"
)

func TestFleetServerHistory(t *testing.T) {
	history := fleetServerHistory([]byte(`{
        "windowEnd":"2026-01-03T09:01:00+09:00",
        "lastObservedAt":"2026-01-03T00:00:09Z",
        "points":[
            {"minute":"2026-01-02T23:01:00Z","observedAt":"2026-01-02T23:00:31Z","cpu":0,"previousSession":true},
            {"minute":"2026-01-02T23:14:00Z","hadGap":true,"clockAnomaly":true},
            {"minute":"2026-01-02T23:34:00Z","observedAt":"2026-01-02T23:33:30Z","disk":10},
            {"minute":"2026-01-03T00:00:00Z","observedAt":"2026-01-03T00:00:09Z","memory":1024,"rx":0,"tx":200,
             "sessionChanged":true,"hadGap":true}
        ]}`))
	if history == nil || len(history.Points) != 4 || history.WindowEnd.Location() != time.UTC || history.LastObservedAt == nil {
		t.Fatalf("malformed projection: %+v", history)
	}
	p := history.Points
	if !p[0].PreviousSession || p[0].Sample == nil || p[0].Sample.CPUMillicores == nil || *p[0].Sample.CPUMillicores != 0 || p[0].Sample.MemoryBytes != nil {
		t.Fatal("zero or partial reading lost")
	}
	for _, m := range p[1:3] {
		if m.Sample != nil || !m.HadGap || !m.ClockAnomaly {
			t.Fatal("clock anomaly treated as measured")
		}
	}
	last := p[3].Sample
	if !p[3].HadGap || !p[3].SessionChanged || last == nil || !last.ObservedAt.Equal(*history.LastObservedAt) ||
		last.NetworkRXBytes == nil || *last.NetworkRXBytes != 0 || last.NetworkTXBytes == nil || *last.NetworkTXBytes != 200 {
		t.Fatal("lost partial minute flags or aggregate counters")
	}
}

func TestFleetServerHistoryBounds(t *testing.T) {
	const start = `{"windowEnd":"2026-01-03T00:01:00Z","points":[`
	const end = `]}`
	const minute = `{"minute":"2026-01-03T00:00:00Z"}`
	if h := fleetServerHistory([]byte(start + end)); h == nil || h.Points == nil || len(h.Points) != 0 {
		t.Fatal("empty bounded history must stay distinguishable from unavailable history")
	}
	for _, bad := range []string{
		"", "null", "{", `{"windowEnd":"2026-01-03T00:01:00Z"}`,
		`{"windowEnd":"2026-01-03T00:01:01Z","points":[]}`,
		start + minute + "," + minute + end, start + strings.Repeat(minute+",", 60) + minute + end,
		start + `{"minute":"2026-01-02T23:00:00Z"}` + end, start + `{"minute":"2026-01-03T00:01:00Z"}` + end,
		start + `{"minute":"2026-01-03T00:00:01Z"}` + end, start + strings.Repeat(" ", 64<<10) + end,
	} {
		if fleetServerHistory([]byte(bad)) != nil {
			t.Fatalf("invalid projection accepted (%d bytes)", len(bad))
		}
	}
}
