package bootstrap

import (
	"context"
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func logID(t *testing.T, value string) work.ID {
	t.Helper()
	id, err := work.ParseID(value)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestLogTransferPermitsFixedAndPlacedSourcesOfTheAgent(t *testing.T) {
	org, otherOrg := logID(t, "00000000-0000-4000-8000-000000000001"), logID(t, "00000000-0000-4000-8000-000000000002")
	agent, app, service := logID(t, "00000000-0000-4000-8000-000000000003"), logID(t, "00000000-0000-4000-8000-000000000004"),
		logID(t, "00000000-0000-4000-8000-000000000005")
	fixed := ports.LogSource{Organization: org, Agent: agent, Epoch: logID(t, "00000000-0000-4000-8000-000000000006"),
		Application: app, Kind: "runtime"}
	foreign := fixed
	foreign.Organization, foreign.Epoch = otherOrg, logID(t, "00000000-0000-4000-8000-000000000007")
	placed := ports.LogSource{Organization: org, Agent: agent, Epoch: work.WorkloadLogEpoch(agent, app, service),
		Application: app, Service: service, Kind: "runtime"}
	live := ports.LogSession{Organization: org, Session: ports.AgentSessionRef{AgentID: agent}}
	transfer := logTransfer{sources: []ports.LogSource{fixed, foreign}, placed: func(_ context.Context, got ports.LogSession) ([]ports.LogSource, error) {
		if got != live {
			t.Fatalf("배치 조회의 세션: %+v", got)
		}
		return []ports.LogSource{placed, fixed, foreign, {Organization: org, Agent: agent}}, nil
	}}
	permitted, err := transfer.permitted(t.Context(), live)
	if err != nil || len(permitted) != 2 || permitted[0] != fixed || permitted[1] != placed {
		t.Fatalf("허용 원천: %+v, %v", permitted, err)
	}
	failure := errors.New("database unavailable")
	transfer.placed = func(context.Context, ports.LogSession) ([]ports.LogSource, error) { return nil, failure }
	if _, err := transfer.permitted(t.Context(), live); !errors.Is(err, failure) {
		t.Fatalf("배치 조회 실패를 감춤: %v", err)
	}
}
