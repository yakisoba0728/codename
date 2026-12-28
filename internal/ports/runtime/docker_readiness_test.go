package runtime

import (
	"testing"
	"time"
)

func TestDockerActionRequiresExplicitHTTPReadinessOnTheServicePort(t *testing.T) {
	in := tmpfsPlacement()
	probe := BackendHealth{Kind: ProbeHTTP, Path: "/", Port: in.Docker.Port, SuccessMin: 200, SuccessMax: 399,
		Interval: 10 * time.Second, Timeout: 3 * time.Second}
	in.Docker.Readiness = probe
	if _, err := NewDockerAction(in); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*BackendHealth){
		"TCP":              func(h *BackendHealth) { h.Kind = ProbeTCP },
		"weak":             func(h *BackendHealth) { h.Weak = true },
		"missing path":     func(h *BackendHealth) { h.Path = "" },
		"different port":   func(h *BackendHealth) { h.Port++ },
		"status minimum":   func(h *BackendHealth) { h.SuccessMin-- },
		"status maximum":   func(h *BackendHealth) { h.SuccessMax++ },
		"partial interval": func(h *BackendHealth) { h.Interval += time.Millisecond },
		"partial timeout":  func(h *BackendHealth) { h.Timeout += time.Millisecond },
	} {
		in.Docker.Readiness = probe
		mutate(&in.Docker.Readiness)
		if _, err := NewDockerAction(in); err == nil {
			t.Errorf("accepted invalid Docker readiness (%s)", name)
		}
	}
}
