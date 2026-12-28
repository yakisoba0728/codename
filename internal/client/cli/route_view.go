package cli

import (
	"fmt"
	"io"
	"strings"
)

// routeSummary prints a Route's TLS termination, certificate owner, certificate expiry and last probe ahead of the
// raw fields (D-014, 2026-12-08, F-RTE-022). An observation counts only while the route's observed generation is its
// current one: the control plane clears the expiry when the generation rises and keeps the old probe time, so a value
// from an earlier generation reads as 관측 없음 (not observed) rather than as current.
func (s *session) routeSummary(w io.Writer, object map[string]any) error {
	if object["kind"] != "Route" {
		return nil
	}
	status, _ := object["status"].(map[string]any)
	if status == nil {
		return nil
	}
	current := false
	if observed, ok := status["observedGeneration"].(interface{ Int64() (int64, error) }); ok {
		if generation, ok := status["routeGeneration"].(interface{ Int64() (int64, error) }); ok {
			a, errA := observed.Int64()
			b, errB := generation.Int64()
			current = errA == nil && errB == nil && a == b && status["pendingChange"] == nil
		}
	}
	unseen := s.t("route.not-observed")
	observation := func(name string) string {
		if value, _ := status[name].(string); current && value != "" {
			return value
		}
		return unseen
	}
	termination, owner := textField(status, "tlsTermination"), unseen
	switch termination {
	case "edge":
		owner = s.t("route.owner-edge")
	case "cloudflare":
		owner = s.t("route.owner-cloudflare")
	}
	if termination == "" || !current {
		termination = unseen
	}
	if termination == unseen {
		owner = unseen
	}
	if _, err := fmt.Fprintln(w, s.t("ui.field-tvalue")); err != nil {
		return err
	}
	for _, line := range [][2]string{{"route.termination", termination}, {"route.owner", owner},
		{"route.expires-at", observation("certificateExpiresAt")}, {"route.last-probe", observation("lastProbeAt")}} {
		if _, err := fmt.Fprintln(w, s.t(line[0])+"\t"+cell(strings.TrimSpace(line[1]))); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}
