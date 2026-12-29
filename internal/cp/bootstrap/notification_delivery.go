package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/secrets"
	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/validate"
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
	result := n.deliver(bounded, lease, delivery)
	return n.Store.FinishNotificationTest(bounded, lease, result)
}

func (n NotificationTests) deliver(ctx context.Context, lease ports.LeaseFence, delivery postgres.NotificationTestDelivery) postgres.NotificationResult {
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
	result := sendNotification(ctx, n.Egress, delivery.NotificationTarget, event, open)
	result.Retry = false
	result.RetryAfterSeconds = 0
	return result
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
	result := sendNotification(bounded, n.Egress, delivery.NotificationTarget, delivery.Event, open)
	return n.Store.FinishOperationNotification(ctx, delivery, result)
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
	event observability.CloudEvent, open openNotificationCredential) postgres.NotificationResult {
	destination, err := ports.ApproveDestination(target.Endpoint)
	if err != nil || egress == nil {
		return postgres.NotificationResult{Outcome: runtime.OutcomeRejected, FailureCode: "destination"}
	}
	discord, err := validate.NotificationDiscordChannel(target.Endpoint)
	if err != nil {
		return postgres.NotificationResult{Outcome: runtime.OutcomeRejected, FailureCode: "destination"}
	}
	result := postgres.NotificationResult{Outcome: runtime.OutcomeRejected, FailureCode: "credential"}
	if discord != "" && (target.Credential.VersionID == (ports.ID{}) || target.Credential.SecretID == (ports.ID{}) ||
		target.Credential.Purpose != "notification") {
		return result
	}
	request, err := notificationRequest(target.Endpoint, discord, event)
	if err != nil {
		return postgres.NotificationResult{Outcome: runtime.OutcomeRejected, FailureCode: "invalid-request"}
	}
	sent := false
	send := func() {
		if sent {
			return
		}
		sent = true
		result = postNotification(ctx, egress, destination, request, discord)
	}
	if target.Credential.VersionID == (ports.ID{}) {
		send()
		return result
	}
	if open == nil {
		return result
	}
	_ = open(func(credential secretvalue.Value) error {
		return credential.Reveal(func(raw []byte) error {
			authorization, err := notificationAuthorization(raw, discord)
			if err != nil {
				return ports.ErrDestination
			}
			request.Header["Authorization"] = []string{authorization}
			defer delete(request.Header, "Authorization")
			send()
			return nil
		})
	})
	return result
}

func notificationRequest(endpoint, discord string, event observability.CloudEvent) (ports.BoundedRequest, error) {
	if discord != "" {
		return discordRequest(discord, event)
	}
	payload, err := json.Marshal(event)
	return ports.BoundedRequest{
		Method: "POST", URL: endpoint, Body: payload,
		Header: map[string][]string{"Content-Type": {"application/cloudevents+json"}},
	}, err
}

func notificationAuthorization(raw []byte, discord string) (string, error) {
	if discord != "" {
		if !validDiscordToken(raw) {
			return "", ports.ErrDestination
		}
		return "Bot " + string(raw), nil
	}
	if len(raw) == 0 || strings.ContainsAny(string(raw), "\r\n\x00") {
		return "", ports.ErrDestination
	}
	return "Bearer " + string(raw), nil
}

func postNotification(ctx context.Context, egress ports.Egress, destination ports.ApprovedDestination,
	request ports.BoundedRequest, discord string) postgres.NotificationResult {
	if ctx.Err() != nil {
		code := "result-unknown"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			code = "timeout"
		}
		return postgres.NotificationResult{Outcome: runtime.OutcomeRejected, FailureCode: code}
	}
	response, err := egress.Do(ctx, destination, request)
	if discord != "" {
		return discordResult(response, err, discord)
	}
	return notificationResponseResult(response.Status, err)
}

func notificationResponseResult(status int, err error) postgres.NotificationResult {
	switch {
	case status >= 200 && status < 300:
		return postgres.NotificationResult{Outcome: runtime.OutcomeObserved}
	case status >= 100 && status < 600:
		return postgres.NotificationResult{Outcome: runtime.OutcomeRejected, FailureCode: "http-" + strconv.Itoa(status),
			Retry: status == 408 || status == 429 || status >= 500}
	case status != 0 || err == nil:
		return postgres.NotificationResult{Outcome: runtime.OutcomeRejected, FailureCode: "invalid-request"}
	case errors.Is(err, ports.ErrDestination):
		return postgres.NotificationResult{Outcome: runtime.OutcomeUnknown, FailureCode: "destination"}
	case errors.Is(err, errcode.REQ006):
		return postgres.NotificationResult{Outcome: runtime.OutcomeUnknown, FailureCode: "invalid-request"}
	case errors.Is(err, context.DeadlineExceeded):
		return postgres.NotificationResult{Outcome: runtime.OutcomeUnknown, FailureCode: "timeout", Retry: true}
	default:
		return postgres.NotificationResult{Outcome: runtime.OutcomeUnknown, FailureCode: "network", Retry: true}
	}
}
