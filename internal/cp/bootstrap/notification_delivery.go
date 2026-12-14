package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/secrets"
	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

type NotificationCredential func(context.Context, ports.ApprovedStepRef, ports.SecretVersionRef, func(secretvalue.Value) error) error

type NotificationTests struct {
	Installation ports.ID
	Keys         func() *secrets.StorageKeyring
	Store        *postgres.Store
	Holder       ports.ID
	Egress       ports.Egress
	Credential   NotificationCredential
	Next         ports.DispatchHandler
}

func (n NotificationTests) Handle(ctx context.Context, notice ports.DispatchNotice) error {
	key := ports.StepKey{OrganizationID: notice.OrganizationID, OperationID: notice.OperationID,
		Step: notice.Step, TrustGeneration: notice.TrustGeneration, HolderID: n.Holder}
	digest, found, err := n.Store.NotificationTestStep(ctx, key)
	if errors.Is(err, postgres.ErrAlreadyDone) {
		return nil
	}
	if err != nil {
		return err
	}
	if !found {
		return n.Next(ctx, notice)
	}
	if err := n.Store.EnsureStep(ctx, key, digest, ports.ID{}, ports.ID{}); err != nil {
		return err
	}
	lease, err := n.Store.Acquire(ctx, key)
	if err != nil {
		return err
	}
	bounded, cancel := context.WithDeadline(ctx, lease.ExpiresAt)
	defer cancel()
	delivery, claimed, err := n.Store.BeginNotificationTest(bounded, lease)
	if err != nil || !claimed {
		return err
	}
	outcome := n.deliver(bounded, lease, delivery)
	return n.Store.FinishNotificationTest(bounded, lease, outcome)
}

func (n NotificationTests) deliver(ctx context.Context, lease ports.LeaseFence, delivery postgres.NotificationTestDelivery) runtime.Outcome {
	op := ports.ID(lease.Key.OperationID)
	event := observability.CloudEvent{
		SpecVersion: "1.0", ID: op, Time: delivery.At, Type: "example.codename.notification.test",
		Source: "/api/v1/operations/" + op.String(),
		Data:   observability.EventData{SubjectRef: observability.EventSubject{Kind: "notification", UID: delivery.Channel}, OperationRef: op},
	}
	open := channelCredential(n.Keys, n.Installation, lease.Key.OrganizationID, delivery.NotificationTarget)
	if n.Credential != nil {
		open = func(use func(secretvalue.Value) error) error {
			return n.Credential(ctx, ports.ApprovedStepRef{Key: lease.Key, Fence: lease}, delivery.Credential, use)
		}
	}
	outcome, _ := sendNotification(ctx, n.Egress, delivery.NotificationTarget, event, open)
	return outcome
}

type OperationNotifications struct {
	Store        *postgres.Store
	Installation ports.ID
	Egress       ports.Egress
	Keys         func() *secrets.StorageKeyring
}

func (n OperationNotifications) Deliver(ctx context.Context, ref ports.DispatchRef) (time.Duration, error) {
	delivery, delay, err := n.Store.BeginOperationNotification(ctx, ref)
	if err != nil || delivery.Delivery == (ports.ID{}) {
		return delay, err
	}
	bounded, cancel := context.WithDeadline(ctx, delivery.ExpiresAt)
	defer cancel()
	open := channelCredential(n.Keys, n.Installation, ref.OrganizationID, delivery.NotificationTarget)
	outcome, retry := sendNotification(bounded, n.Egress, delivery.NotificationTarget, delivery.Event, open)
	return n.Store.FinishOperationNotification(ctx, delivery, outcome == runtime.OutcomeObserved, retry)
}

type openNotificationCredential func(func(secretvalue.Value) error) error

func channelCredential(keys func() *secrets.StorageKeyring, installation, org ports.ID, target postgres.NotificationTarget) openNotificationCredential {
	return func(use func(secretvalue.Value) error) error {
		if keys == nil {
			return errcode.SECRET001
		}
		scope := model.ScopeRef{InstallationID: installation, OrganizationID: org}
		return keys().WithNotificationCredential(scope, target.Credential, target.Payload, use)
	}
}

func sendNotification(ctx context.Context, egress ports.Egress, target postgres.NotificationTarget,
	event observability.CloudEvent, open openNotificationCredential) (runtime.Outcome, bool) {
	destination, err := ports.ApproveDestination(target.Endpoint)
	if err != nil || egress == nil {
		return runtime.OutcomeRejected, false
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return runtime.OutcomeRejected, false
	}
	request := ports.BoundedRequest{
		Method: "POST", URL: target.Endpoint, Body: payload,
		Header: map[string][]string{"Content-Type": {"application/cloudevents+json"}},
	}
	outcome, retry, sent := runtime.OutcomeRejected, false, false
	send := func() {
		if sent || ctx.Err() != nil {
			return
		}
		sent = true
		response, err := egress.Do(ctx, destination, request)
		switch {
		case response.Status >= 200 && response.Status < 300:
			outcome = runtime.OutcomeObserved
		case response.Status == 408 || response.Status == 429 || response.Status >= 500 && response.Status < 600:
			retry = true
		case err != nil && response.Status == 0:
			outcome = runtime.OutcomeUnknown
			retry = !errors.Is(err, ports.ErrDestination) && !errors.Is(err, errcode.REQ006)
		}
	}
	if target.Credential.VersionID == (ports.ID{}) {
		send()
		return outcome, retry
	}
	if open == nil {
		return outcome, false
	}
	_ = open(func(credential secretvalue.Value) error {
		return credential.Reveal(func(raw []byte) error {
			if len(raw) == 0 || strings.ContainsAny(string(raw), "\r\n\x00") {
				return ports.ErrDestination
			}
			request.Header["Authorization"] = []string{"Bearer " + string(raw)}
			defer delete(request.Header, "Authorization")
			send()
			return nil
		})
	})
	return outcome, retry
}
