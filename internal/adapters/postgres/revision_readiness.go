package postgres

import (
	"bytes"
	"encoding/json"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// Both issuers use the selected revision. A later edit of the application
// must not change the checks signed for an older revision or a rollback.
// Project only probe and port metadata, never the service environment.
const revisionReadiness = `CASE WHEN revision.immutable_spec->'services'->service.name::text ? 'probes'
   THEN jsonb_build_object('probes',revision.immutable_spec->'services'->service.name::text->'probes',
                           'ports',revision.immutable_spec->'services'->service.name::text->'ports') END`

type serviceChecks struct {
	Probes json.RawMessage
	Ports  []struct {
		Protocol string
		Port     int32
	}
}

func revisionHTTPReadiness(raw []byte) (work.HTTPReadiness, error) {
	if len(raw) == 0 {
		return work.HTTPReadiness{}, nil
	}
	var service serviceChecks
	if json.Unmarshal(raw, &service) != nil || len(service.Probes) == 0 {
		return work.HTTPReadiness{}, errcode.WORK001
	}
	return service.readiness()
}

// The first deployment form describes one HTTP port. A named route cannot
// select a different port for that check. Refuse unsupported probes instead
// of reserving a slot for work that would ignore them.
func (s serviceChecks) readiness() (work.HTTPReadiness, error) {
	if len(s.Probes) == 0 {
		return work.HTTPReadiness{}, nil
	}
	if len(s.Ports) != 1 || s.Ports[0].Protocol != "http" || s.Ports[0].Port < 1 || s.Ports[0].Port > 65535 {
		return work.HTTPReadiness{}, errcode.WORK001
	}
	var probes struct {
		Readiness struct {
			HTTPGet           struct{ Path string } `json:"httpGet"`
			Interval, Timeout int32
		}
	}
	d := json.NewDecoder(bytes.NewReader(s.Probes))
	d.DisallowUnknownFields()
	if d.Decode(&probes) != nil {
		return work.HTTPReadiness{}, errcode.WORK001
	}
	p := probes.Readiness
	check := work.HTTPReadiness{Path: p.HTTPGet.Path, IntervalSeconds: p.Interval, TimeoutSeconds: p.Timeout}
	if !check.Valid() {
		return work.HTTPReadiness{}, errcode.WORK001
	}
	return check, nil
}
