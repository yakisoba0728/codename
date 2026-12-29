package work

import (
	"time"

	"github.com/codename-dev/codename/internal/platform/validate"
)

const MaxHTTPReadinessPath = 1024

// HTTPReadiness belongs to one immutable service revision. A zero value
// means the service did not declare an HTTP check.
type HTTPReadiness struct {
	Path                            string
	IntervalSeconds, TimeoutSeconds int32
}

func (p HTTPReadiness) Valid() bool {
	return p.IntervalSeconds >= 1 && p.IntervalSeconds <= 300 &&
		p.TimeoutSeconds >= 1 && p.TimeoutSeconds <= 60 &&
		len(p.Path) <= MaxHTTPReadinessPath && validate.HTTPProbePath(p.Path)
}

// EdgeHealth uses the same GET and success codes at the published endpoint.
// The edge has its own three-second failover cycle and two-second probe budget.
// Port zero means to check the exact published address, never a container port.
func (p HTTPReadiness) EdgeHealth() BackendHealth {
	if p == (HTTPReadiness{}) {
		return BackendHealth{}
	}
	return BackendHealth{Kind: ProbeHTTP, Path: p.Path, SuccessMin: 200, SuccessMax: 399,
		Interval: time.Duration(min(p.IntervalSeconds, 3)) * time.Second,
		Timeout:  time.Duration(min(p.TimeoutSeconds, 2)) * time.Second}
}
