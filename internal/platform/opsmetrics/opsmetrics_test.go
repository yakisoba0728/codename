package opsmetrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEncodeGolden(t *testing.T) {
	got := string(Encode([]Metric{
		{Name: "codename_zeta", Help: "Line one\nback\\slash.", Type: "counter", Samples: []Sample{
			{Labels: map[string]string{"role": "b\"q\\\n"}, Value: 2},
			{Labels: map[string]string{"role": "a", "extra": "x"}, Value: 1.5},
		}},
		Gauge("codename_alpha", "First.", 3),
		Gauge("codename_beta", "Second.", 0),
	}))
	want := "# HELP codename_alpha First.\n# TYPE codename_alpha gauge\ncodename_alpha 3\n" +
		"# HELP codename_beta Second.\n# TYPE codename_beta gauge\ncodename_beta 0\n" +
		"# HELP codename_zeta Line one\\nback\\\\slash.\n# TYPE codename_zeta counter\n" +
		"codename_zeta{extra=\"x\",role=\"a\"} 1.5\n" +
		"codename_zeta{role=\"b\\\"q\\\\\\n\"} 2\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestHandler(t *testing.T) {
	var registry Registry
	registry.Register(func() []Metric { return []Metric{Gauge("codename_up", "Up.", 1)} })
	handler := registry.Handler()
	cases := []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/metrics", http.StatusOK},
		{http.MethodHead, "/metrics", http.StatusOK},
		{http.MethodPost, "/metrics", http.StatusMethodNotAllowed},
		{http.MethodGet, "/other", http.StatusNotFound},
		{http.MethodPost, "/other", http.StatusNotFound},
	}
	for _, c := range cases {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), c.method, c.path, nil))
		if recorder.Code != c.status {
			t.Fatalf("%s %s = %d, want %d", c.method, c.path, recorder.Code, c.status)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if recorder.Header().Get("Content-Type") != "text/plain; version=0.0.4; charset=utf-8" ||
		recorder.Header().Get("Cache-Control") != "no-store" || !strings.Contains(recorder.Body.String(), "codename_up 1\n") {
		t.Fatalf("headers %v body %q", recorder.Header(), recorder.Body.String())
	}
}

func TestProcessMetrics(t *testing.T) {
	body := string(Encode(Process("worker", time.Unix(1700000000, 0))()))
	for _, want := range []string{`codename_build_info{go_version="go`, `role="worker"`, "codename_process_start_time_seconds 1.7e+09\n", "go_goroutines ", "go_memstats_heap_alloc_bytes "} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in\n%s", want, body)
		}
	}
}

func TestValidateAddress(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "127.0.0.1:9464", "[::1]:0", "[::ffff:127.0.0.1]:9464"} {
		if err := ValidateAddress(address); err != nil {
			t.Fatalf("%s: %v", address, err)
		}
	}
	for _, address := range []string{"", "0.0.0.0:9464", "10.0.0.5:9464", "localhost:9464", "[::]:9464", "127.0.0.1", ":9464"} {
		if err := ValidateAddress(address); !errors.Is(err, ErrAddress) {
			t.Fatalf("%q accepted: %v", address, err)
		}
	}
}

func TestDatabaseUpHandlerCachesProbe(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var pings int
	var pingErr error
	var registry Registry
	registry.Register(DatabaseUp(t.Context(), func(ctx context.Context) error {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > time.Second {
			t.Errorf("ping deadline = %v, %v", deadline, ok)
		}
		pings++
		return pingErr
	}, func() time.Time { return now }))
	handler := registry.Handler()
	scrape := func() string {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
		return recorder.Body.String()
	}
	steps := []struct {
		advance time.Duration
		err     error
		value   string
		pings   int
	}{
		{0, nil, "codename_database_up 1\n", 1},
		{4*time.Second + 999*time.Millisecond, errors.New("down"), "codename_database_up 1\n", 1},
		{time.Millisecond, errors.New("down"), "codename_database_up 0\n", 2},
		{time.Second, nil, "codename_database_up 0\n", 2},
		{4 * time.Second, nil, "codename_database_up 1\n", 3},
	}
	for i, step := range steps {
		now, pingErr = now.Add(step.advance), step.err
		if body := scrape(); !strings.Contains(body, step.value) || !strings.Contains(body, "# TYPE codename_database_up gauge\n") || pings != step.pings {
			t.Fatalf("step %d: pings=%d body=%q", i, pings, body)
		}
	}
}
