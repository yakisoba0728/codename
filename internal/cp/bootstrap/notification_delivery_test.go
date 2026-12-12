package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

type notificationResponse struct {
	status int
	err    error
}

func (r notificationResponse) Do(_ context.Context, _ ports.ApprovedDestination, _ ports.BoundedRequest) (ports.BoundedResponse, error) {
	return ports.BoundedResponse{Status: r.status}, r.err
}

func TestNotificationResponse(t *testing.T) {
	for _, tc := range []struct {
		status int
		err    error
		want   runtime.Outcome
		retry  bool
	}{
		{204, nil, runtime.OutcomeObserved, false},
		{302, nil, runtime.OutcomeRejected, false},
		{400, nil, runtime.OutcomeRejected, false},
		{408, nil, runtime.OutcomeRejected, true},
		{429, nil, runtime.OutcomeRejected, true},
		{502, nil, runtime.OutcomeRejected, true},
		{0, errors.New("connection lost"), runtime.OutcomeUnknown, true},
		{0, ports.ErrDestination, runtime.OutcomeUnknown, false},
	} {
		target := postgres.NotificationTarget{Endpoint: "https://receiver.example.test/events"}
		got, retry := sendNotification(t.Context(), notificationResponse{tc.status, tc.err}, target, observability.CloudEvent{}, nil)
		if got != tc.want || retry != tc.retry {
			t.Errorf("status=%d err=%v result=%v retry=%t", tc.status, tc.err, got, retry)
		}
	}
}

func TestNotificationCredential(t *testing.T) {
	target := postgres.NotificationTarget{Endpoint: "https://receiver.example.test/events",
		Credential: ports.SecretVersionRef{SecretID: ports.ID{1}, VersionID: ports.ID{2}, Purpose: "notification"}}
	outcome, retry := sendNotification(t.Context(), notificationResponse{status: 204}, target, observability.CloudEvent{},
		channelCredential(nil, ports.ID{3}, ports.ID{4}, target))
	if outcome != runtime.OutcomeRejected || retry {
		t.Fatal("sent an uncredentialed request")
	}
	credential := secretvalue.New([]byte("synthetic-token"))
	defer credential.Destroy()
	var headers map[string][]string
	sent := 0
	record := backupProbeEgress(func(_ ports.ApprovedDestination, request ports.BoundedRequest) (ports.BoundedResponse, error) {
		sent++
		headers = request.Header
		if len(headers["Authorization"]) != 1 || headers["Authorization"][0] != "Bearer synthetic-token" ||
			bytes.Contains(request.Body, []byte("synthetic-token")) {
			t.Fatal("credential missing from header or included in event")
		}
		return ports.BoundedResponse{Status: 202}, nil
	})
	outcome, retry = sendNotification(t.Context(), record, target, observability.CloudEvent{}, func(use func(secretvalue.Value) error) error {
		if err := use(credential); err != nil {
			return err
		}
		return use(credential)
	})
	if outcome != runtime.OutcomeObserved || retry || sent != 1 || headers["Authorization"] != nil {
		t.Fatal("expected one delivery and a cleared authorization header")
	}
}
