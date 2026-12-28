package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/platform/errcode"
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
		code   string
	}{
		{204, nil, runtime.OutcomeObserved, false, ""},
		{302, nil, runtime.OutcomeRejected, false, "http-302"},
		{400, nil, runtime.OutcomeRejected, false, "http-400"},
		{408, nil, runtime.OutcomeRejected, true, "http-408"},
		{429, nil, runtime.OutcomeRejected, true, "http-429"},
		{502, nil, runtime.OutcomeRejected, true, "http-502"},
		{503, errors.New("sensitive receiver body"), runtime.OutcomeRejected, true, "http-503"},
		{0, errors.New("connection lost to https://private.example.test/?token=secret"), runtime.OutcomeUnknown, true, "network"},
		{0, context.DeadlineExceeded, runtime.OutcomeUnknown, true, "timeout"},
		{0, ports.ErrDestination, runtime.OutcomeUnknown, false, "destination"},
		{0, errcode.REQ006, runtime.OutcomeUnknown, false, "invalid-request"},
		{999, nil, runtime.OutcomeRejected, false, "invalid-request"},
	} {
		target := postgres.NotificationTarget{Endpoint: "https://receiver.example.test/events"}
		got := sendNotification(t.Context(), notificationResponse{tc.status, tc.err}, target, observability.CloudEvent{}, nil)
		if got.Outcome != tc.want || got.Retry != tc.retry || got.FailureCode != tc.code {
			t.Errorf("status=%d err=%v result=%+v", tc.status, tc.err, got)
		}
	}
}

func TestNotificationCredential(t *testing.T) {
	target := postgres.NotificationTarget{Endpoint: "https://receiver.example.test/events",
		Credential: ports.SecretVersionRef{SecretID: ports.ID{1}, VersionID: ports.ID{2}, Purpose: "notification"}}
	result := sendNotification(t.Context(), notificationResponse{status: 204}, target, observability.CloudEvent{},
		channelCredential(nil, ports.ID{3}, ports.ID{4}, target))
	if result.Outcome != runtime.OutcomeRejected || result.Retry || result.FailureCode != "credential" {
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
	result = sendNotification(t.Context(), record, target, observability.CloudEvent{}, func(use func(secretvalue.Value) error) error {
		if err := use(credential); err != nil {
			return err
		}
		return use(credential)
	})
	if result.Outcome != runtime.OutcomeObserved || result.Retry || result.FailureCode != "" || sent != 1 || headers["Authorization"] != nil {
		t.Fatal("expected one delivery and a cleared authorization header")
	}
}

func TestNotificationTestRemainsOneShotAfterTransientFailure(t *testing.T) {
	tests := NotificationTests{Egress: notificationResponse{status: 503}}
	got := tests.deliver(t.Context(), ports.LeaseFence{}, postgres.NotificationTestDelivery{
		NotificationTarget: postgres.NotificationTarget{Endpoint: "https://receiver.example.test/events"},
	})
	if got.Outcome != runtime.OutcomeRejected || got.Retry || got.FailureCode != "http-503" {
		t.Fatalf("one-shot test = %+v", got)
	}
}
