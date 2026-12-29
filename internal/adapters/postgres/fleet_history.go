package postgres

import (
	"encoding/json"
	"time"

	"github.com/codename-dev/codename/internal/ports"
)

// The DB projection contains only measurements and flags. No session, agent,
// target or organization identifiers ever cross the history boundary.
type storedMinute struct {
	Minute                                                time.Time
	ObservedAt                                            *time.Time
	CPU, Memory, Disk, RX, TX                             *int64
	HadGap, ClockAnomaly, SessionChanged, PreviousSession bool
}

func fleetServerHistory(raw []byte) *ports.FleetServerMetricsHistory {
	var data struct {
		WindowEnd      time.Time
		LastObservedAt *time.Time
		Points         []storedMinute
	}
	// An unusable optional projection cannot take down the inventory read.
	if len(raw) == 0 || len(raw) > 64<<10 || json.Unmarshal(raw, &data) != nil ||
		data.WindowEnd.IsZero() || !data.WindowEnd.Equal(data.WindowEnd.Truncate(time.Minute)) ||
		len(data.Points) > 60 || data.Points == nil {
		return nil
	}
	history := &ports.FleetServerMetricsHistory{WindowEnd: data.WindowEnd.UTC(),
		Points: make([]ports.FleetServerMetricsMinute, 0, len(data.Points))}
	if data.LastObservedAt != nil && !data.LastObservedAt.IsZero() && data.LastObservedAt.Before(data.WindowEnd.Add(5*time.Second)) {
		history.LastObservedAt = new(data.LastObservedAt.UTC())
	}
	start := data.WindowEnd.Add(-time.Hour)
	for _, m := range data.Points {
		if m.Minute.Before(start) || !m.Minute.Before(data.WindowEnd) || !m.Minute.Equal(m.Minute.Truncate(time.Minute)) {
			return nil
		}
		point := ports.FleetServerMetricsMinute{Minute: m.Minute.UTC(), HadGap: m.HadGap,
			ClockAnomaly: m.ClockAnomaly, SessionChanged: m.SessionChanged, PreviousSession: m.PreviousSession}
		if m.ObservedAt != nil {
			if !m.ObservedAt.After(m.Minute.Add(-30*time.Second)) || !m.ObservedAt.Before(m.Minute.Add(65*time.Second)) {
				point.ClockAnomaly, point.HadGap = true, true
			} else {
				point.Sample = &ports.FleetServerMetrics{ObservedAt: m.ObservedAt.UTC(), CPUMillicores: m.CPU,
					MemoryBytes: m.Memory, DiskBytes: m.Disk, NetworkRXBytes: m.RX, NetworkTXBytes: m.TX}
			}
		}
		history.Points = append(history.Points, point)
		start = m.Minute.Add(time.Minute)
	}
	return history
}
