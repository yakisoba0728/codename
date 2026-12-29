//go:build linux && deploy && integration

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	receiverRole     = "rollout-receiver"
	rolloutFailed    = "example.codename.deployment.failed"
	rolloutRecovered = "example.codename.deployment.recovered"
)

// The receiver runs on the stack's isolated network. It has no route out
// of the lab. Neither the worker's egress policy nor its TLS checks change.
func prepareRolloutReceiver(s *fullStack) {
	t := s.t
	t.Helper()
	address := s.lab.hostAddress(publisherRole).Next()
	if !s.lab.subnet.Contains(address.Next()) {
		t.Fatal("no lab address available for the rollout receiver")
	}
	s.lab.addresses[receiverRole] = address
	dir := filepath.Join(s.lab.dir, receiverRole)
	require(t, os.Mkdir(dir, 0o700))
	cert, key := s.lab.issue(s.lab.host(receiverRole))
	defer clear(key)
	require(t, os.WriteFile(filepath.Join(dir, "tls.crt"), cert, 0o600))
	require(t, os.WriteFile(filepath.Join(dir, "tls.key"), key, 0o600))
	binary, err := os.Executable()
	require(t, err)
	s.removeOnCleanup(receiverRole)
	s.run("-d", "--name", s.container(receiverRole), "--network", s.lab.name, "--ip", address.String(),
		"--user", fmt.Sprintf("%d:%d", os.Geteuid(), os.Getegid()), "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--read-only", "--sysctl", "net.ipv4.ip_unprivileged_port_start=443", "--tmpfs", "/var/lib/postgresql",
		"-v", binary+":/probe:ro", "-v", dir+":/receiver", "-e", "CN_E2E_ROLLOUT_RECEIVER=1",
		"--entrypoint", "/probe", verifyPeerImage, "-test.run=^TestRolloutReceiver$", "-test.timeout=3h")
}

type rolloutDelivery struct {
	Event     observability.CloudEvent
	Status    int
	Duplicate bool
}

// TestRolloutReceiver records the first failure before returning 503. Its
// retry must have the same body and be acknowledged without a second effect.
func TestRolloutReceiver(t *testing.T) {
	if os.Getenv("CN_E2E_ROLLOUT_RECEIVER") != "1" {
		t.Skip("only runs inside the stack's webhook receiver")
	}
	var mu sync.Mutex
	seen := make(map[string]bool)
	var calls []rolloutDelivery
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/events" ||
			r.Header.Get("Content-Type") != "application/cloudevents+json" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var event observability.CloudEvent
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil || json.Unmarshal(body, &event) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		canonical, err := json.Marshal(event)
		if err != nil || !bytes.Equal(canonical, body) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		key := event.Source + "/" + event.ID.String()
		call := rolloutDelivery{event, http.StatusNoContent, seen[key]}
		if event.Type == rolloutFailed && !call.Duplicate {
			call.Status = http.StatusServiceUnavailable
		}
		seen[key] = true
		calls = append(calls, call)
		data, err := json.Marshal(calls)
		if err != nil || os.WriteFile("/receiver/calls.new", data, 0o600) != nil || os.Rename("/receiver/calls.new", "/receiver/calls") != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(call.Status)
	})
	peer := &http.Server{Addr: ":443", Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	require(t, peer.ListenAndServeTLS("/receiver/tls.crt", "/receiver/tls.key"))
}

func (s *fullStack) subscribeRollouts(t *testing.T) {
	t.Helper()
	op := s.planApply(t, "/api/v1/organizations/"+s.org+"/notifications/plan", map[string]any{
		"baseGeneration": 0, "name": receiverRole, "enabled": true,
		"endpoint":   "https://" + s.lab.host(receiverRole) + "/events",
		"eventTypes": []string{rolloutFailed, rolloutRecovered, "example.codename.operation.failed"},
	})
	s.waitProductOperation(t, op.Metadata.Uid, server.OperationPhaseSucceeded)
}

func (s *fullStack) checkRolloutNotifications(t *testing.T, failed, rollback server.UID) {
	t.Helper()
	var count, delivered int
	s.wait("failure retry and rollback recovery deliveries", receiverRole, func() bool {
		require(t, s.admin.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE outcome='delivered')
FROM codename.notification_deliveries d JOIN codename.notification_channels c ON (c.org_id,c.id)=(d.org_id,d.channel_id)
WHERE c.org_id=$1 AND c.name=$2`, s.org, receiverRole).Scan(&count, &delivered))
		return delivered >= 2 || count > 3
	})
	var calls []rolloutDelivery
	raw, err := os.ReadFile(filepath.Join(s.lab.dir, receiverRole, "calls"))
	require(t, err)
	require(t, json.Unmarshal(raw, &calls))
	writeTrafficEvidence(t, "e2e-09-notifications.json", calls)
	if count != 3 || delivered != 2 || len(calls) != 3 {
		t.Fatalf("unexpected deployment notification attempts %d, deliveries %d, received %d", count, delivered, len(calls))
	}
	var failures, recoveries []rolloutDelivery
	for _, call := range calls {
		event := call.Event
		op := event.Data.OperationRef
		if event.SpecVersion != "1.0" || event.ID == (work.ID{}) || event.Time.IsZero() ||
			event.Source != "/api/v1/operations/"+op.String() || event.Data.SubjectRef != (observability.EventSubject{Kind: "Operation", UID: op}) {
			t.Fatal("invalid deployment CloudEvent")
		}
		switch {
		case event.Type == rolloutFailed && op == work.ID(failed):
			failures = append(failures, call)
		case event.Type == rolloutRecovered && op == work.ID(rollback):
			recoveries = append(recoveries, call)
		default:
			t.Fatal("notification did not belong to the failed deployment or the first successful rollback")
		}
	}
	if len(failures) != 2 || failures[0].Duplicate || !failures[1].Duplicate || failures[0].Event != failures[1].Event ||
		failures[0].Status != http.StatusServiceUnavailable || failures[1].Status != http.StatusNoContent ||
		len(recoveries) != 1 || recoveries[0].Duplicate || recoveries[0].Status != http.StatusNoContent || recoveries[0].Event.ID == failures[0].Event.ID {
		t.Fatal("expected an identical failure retry and one distinct recovery")
	}
	var channels server.NotificationSummaryPage
	decode(t, s.api.call(t, http.MethodGet, "/api/v1/organizations/"+s.org+"/notifications", s.owner.session, nil, nil),
		http.StatusOK, "read notification delivery", &channels)
	if len(channels.Items) != 1 || channels.Items[0].Name != receiverRole || channels.Items[0].LastDeliveryAt == nil ||
		channels.Items[0].LastDeliveryStatus == nil || *channels.Items[0].LastDeliveryStatus != server.NotificationSummaryLastDeliveryStatusDelivered {
		t.Fatal("the notification channel did not report successful delivery")
	}
}
