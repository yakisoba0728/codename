// Package opsmetrics renders operator metrics in the Prometheus text exposition format (version 0.0.4).
package opsmetrics

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/codename-dev/codename/internal/platform/lifecycle"
)

const contentType = "text/plain; version=0.0.4; charset=utf-8"

var ErrAddress = errors.New("metrics address must be a loopback IP literal with a port")

// Sample is one labelled value of a metric family.
type Sample struct {
	Labels map[string]string
	Value  float64
}

// Metric is one named family. Type is "gauge" or "counter".
type Metric struct {
	Name, Help, Type string
	Samples          []Sample
}

// Source returns the current metrics. It must not return secrets or user-chosen names.
type Source func() []Metric

// Registry gathers sources into one deterministic exposition.
type Registry struct {
	mu      sync.Mutex
	sources []Source
}

func (r *Registry) Register(source Source) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sources = append(r.sources, source)
}

// Gauge builds a single unlabelled gauge.
func Gauge(name, help string, value float64) Metric {
	return Metric{Name: name, Help: help, Type: "gauge", Samples: []Sample{{Value: value}}}
}

const (
	databasePingTimeout = time.Second
	databaseCacheTTL    = 5 * time.Second
)

// DatabaseUp reports codename_database_up from ping, which ends with ctx. The probe is bounded by one second and its
// result is reused for five seconds, so scrapes never reach the pool more than once per window.
func DatabaseUp(ctx context.Context, ping func(context.Context) error, now func() time.Time) Source {
	var (
		mu        sync.Mutex
		checked   time.Time
		available float64
	)
	return func() []Metric {
		mu.Lock()
		defer mu.Unlock()
		if at := now(); checked.IsZero() || at.Sub(checked) >= databaseCacheTTL || at.Before(checked) {
			ctx, cancel := context.WithTimeout(ctx, databasePingTimeout)
			available = 0
			if ping(ctx) == nil {
				available = 1
			}
			cancel()
			checked = at
		}
		return []Metric{Gauge("codename_database_up", "Whether the role's database pool answered a ping (1) or not (0).", available)}
	}
}

// ValidateAddress accepts only a literal loopback IP with a port.
func ValidateAddress(address string) error {
	parsed, err := netip.ParseAddrPort(address)
	if err != nil || !parsed.Addr().Unmap().IsLoopback() {
		return ErrAddress
	}
	return nil
}

// Server serves one registry on a loopback listener.
type Server struct {
	Address string
	server  *http.Server
	task    *lifecycle.Task
}

// Start listens on a loopback address and serves the registry until Close.
func (r *Registry) Start(ctx context.Context, address string) (*Server, error) {
	if err := ValidateAddress(address); err != nil {
		return nil, err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: r.Handler(), ReadHeaderTimeout: 5 * time.Second}
	return &Server{Address: listener.Addr().String(), server: server, task: lifecycle.Start(func() error {
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})}, nil
}

// Close stops serving and waits for the listener to be released. A nil Server is a no-op.
func (s *Server) Close() {
	if s == nil {
		return
	}
	_ = s.server.Close()
	_ = s.task.Wait()
}

// Handler serves GET and HEAD on /metrics only.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/metrics" {
			http.NotFound(w, req)
			return
		}
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.mu.Lock()
		sources := slices.Clone(r.sources)
		r.mu.Unlock()
		var metrics []Metric
		for _, source := range sources {
			metrics = append(metrics, source()...)
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(Encode(metrics))
	})
}

// Encode renders metrics sorted by name, then by label set.
func Encode(metrics []Metric) []byte {
	sorted := slices.Clone(metrics)
	slices.SortStableFunc(sorted, func(a, b Metric) int { return strings.Compare(a.Name, b.Name) })
	var out bytes.Buffer
	for _, metric := range sorted {
		out.WriteString("# HELP " + metric.Name + " " + escape(metric.Help, false) + "\n")
		out.WriteString("# TYPE " + metric.Name + " " + metric.Type + "\n")
		lines := make([]string, 0, len(metric.Samples))
		for _, sample := range metric.Samples {
			lines = append(lines, metric.Name+labels(sample.Labels)+" "+formatValue(sample.Value)+"\n")
		}
		slices.Sort(lines)
		for _, line := range lines {
			out.WriteString(line)
		}
	}
	return out.Bytes()
}

func labels(set map[string]string) string {
	if len(set) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteByte('{')
	for i, name := range slices.Sorted(maps.Keys(set)) {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(name + `="` + escape(set[name], true) + `"`)
	}
	out.WriteByte('}')
	return out.String()
}

func escape(text string, quote bool) string {
	text = strings.ReplaceAll(text, `\`, `\\`)
	text = strings.ReplaceAll(text, "\n", `\n`)
	if quote {
		text = strings.ReplaceAll(text, `"`, `\"`)
	}
	return text
}

func formatValue(value float64) string {
	switch {
	case value != value:
		return "NaN"
	case value > 1.7976931348623157e308:
		return "+Inf"
	case value < -1.7976931348623157e308:
		return "-Inf"
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}

// Process reports build and runtime gauges for one control-plane role.
func Process(role string, started time.Time) Source {
	revision := "unknown"
	goVersion := runtime.Version()
	if info, ok := debug.ReadBuildInfo(); ok {
		goVersion = info.GoVersion
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && setting.Value != "" {
				revision = setting.Value
			}
		}
	}
	return func() []Metric {
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		return []Metric{
			{Name: "codename_build_info", Help: "Build information for this control-plane role.", Type: "gauge",
				Samples: []Sample{{Labels: map[string]string{"role": role, "go_version": goVersion, "revision": revision}, Value: 1}}},
			Gauge("codename_process_start_time_seconds", "Start time of the process in Unix seconds.", float64(started.Unix())),
			Gauge("go_goroutines", "Number of goroutines that currently exist.", float64(runtime.NumGoroutine())),
			Gauge("go_memstats_heap_alloc_bytes", "Number of heap bytes allocated and still in use.", float64(memory.HeapAlloc)),
		}
	}
}
