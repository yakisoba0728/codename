package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/codename-dev/codename/internal/domain/observability"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

const maxNotificationAttempts = 3

// NotificationResult records a bounded failure classification only. Worker
// errors, destination URLs and receiver bodies stay out of delivery history.
type NotificationResult struct {
	Outcome     runtime.Outcome
	Retry       bool
	FailureCode string
	// Provider guidance may only extend the existing backoff. The original
	// attempt budget, durable claim and channel generation still apply.
	RetryAfterSeconds int32
}

type NotificationTarget struct {
	Channel    ports.ID
	Endpoint   string
	Credential ports.SecretVersionRef
	Payload    ports.StorageCiphertext
}

type OperationNotification struct {
	NotificationTarget
	Event        observability.CloudEvent
	Organization ports.ID
	Delivery     ports.ID
	Attempt      int32
	ExpiresAt    time.Time
}

func operationNotificationEvent(scope model.ScopeRef, row sqlgen.LockOperationNotificationRow) (observability.Notification, bool) {
	phase := model.OperationPhase(row.Phase)
	// Project the committed transition even after a resume or completion.
	switch {
	case strings.HasSuffix(row.EventType, ".queued"):
		phase = model.OperationQueued
	case strings.HasSuffix(row.EventType, ".held"):
		phase = model.OperationHeld
	}
	eventScope := scope
	eventScope.ProjectID, eventScope.EnvironmentID = row.ProjectID.Bytes, row.EnvironmentID.Bytes
	event, err := observability.NewOperationEvent(row.EventID.Bytes, eventScope, row.OperationID.Bytes, row.OccurredAt.Time, phase)
	if err != nil {
		return observability.Notification{}, false
	}
	event, ok := event.ForAction(model.Action(row.Action), observability.EventType(row.EventType))
	if !ok {
		return observability.Notification{}, false
	}
	sub := observability.Subscription{Destination: row.ChannelID.Bytes, Scope: scope}
	for _, kind := range row.EventTypes {
		sub.EventTypes = append(sub.EventTypes, observability.EventType(kind))
	}
	return observability.NotificationFor(event, sub)
}

// BeginOperationNotification commits an attempt before returning a target.
// The outbox row serializes claims even before the first delivery row exists.
// A zero delivery means either completion or a durable wait indicated by delay.
func (s *Store) BeginOperationNotification(ctx context.Context, ref ports.DispatchRef) (OperationNotification, time.Duration, error) {
	var result OperationNotification
	var delay time.Duration
	err := s.inWorkerTx(ctx, ref.OrganizationID, func(_ pgx.Tx, q *sqlgen.Queries) error {
		key := sqlgen.LockOperationNotificationParams{OrgID: postgresID(ref.OrganizationID),
			OutboxID: postgresID(ref.OutboxID), InstallationID: postgresID(s.installation)}
		// Recovery must not change the trust generation between reading the
		// installation and committing the claim. Never hold this lock over HTTP.
		if err := q.ShareTrustLock(ctx, key.InstallationID); err != nil {
			return databaseError("could not lock installation trust", err)
		}
		row, err := q.LockOperationNotification(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return databaseError("could not lock operation notification", err)
		}
		next, err := prepareNotificationAttempt(ctx, q, ref.OrganizationID, row)
		if err != nil || next.attempt == 0 {
			delay = next.delay
			return err
		}
		scope := model.ScopeRef{InstallationID: s.installation, OrganizationID: ref.OrganizationID}
		notice, ok := operationNotificationEvent(scope, row)
		if !ok {
			return nil
		}
		if err := recordNotificationEvent(ctx, q, ref.OrganizationID, row, notice.Payload); err != nil {
			return err
		}
		claim, err := q.ClaimOperationNotification(ctx, sqlgen.ClaimOperationNotificationParams{
			OrgID: key.OrgID, ChannelID: row.ChannelID, EventID: row.EventID, Attempt: next.attempt,
			ChannelGeneration: row.ChannelGeneration, TrustGeneration: row.TrustGeneration,
		})
		if err != nil {
			return databaseError("could not claim operation notification", err)
		}
		result = OperationNotification{Organization: ref.OrganizationID, Delivery: claim.ID.Bytes, Attempt: next.attempt,
			ExpiresAt: claim.RetryAt.Time, Event: notice.Payload,
			NotificationTarget: NotificationTarget{Channel: notice.Destination, Endpoint: row.Endpoint}}
		if row.CredentialVersionID.Valid {
			result.Credential = ports.SecretVersionRef{SecretID: row.SecretID.Bytes, VersionID: row.CredentialVersionID.Bytes, Purpose: "notification"}
			result.Payload = ports.StorageCiphertext{KeyID: row.KeyID.String, Data: row.Ciphertext}
		}
		return nil
	})
	if err != nil {
		return OperationNotification{}, 0, err
	}
	return result, delay, nil
}

func recordNotificationEvent(ctx context.Context, q *sqlgen.Queries, org ports.ID, row sqlgen.LockOperationNotificationRow, event observability.CloudEvent) error {
	data, err := json.Marshal(event.Data)
	if err != nil {
		return err
	}
	return databaseError("could not record notification event", q.RecordNotificationEvent(ctx, sqlgen.RecordNotificationEventParams{
		OrgID: postgresID(org), ID: row.EventID, ProjectID: row.ProjectID, EnvironmentID: row.EnvironmentID,
		EventType: row.EventType, Source: event.Source, OccurredAt: row.OccurredAt, Payload: data,
	}))
}

type notificationAttempt struct {
	attempt int32
	delay   time.Duration
	expire  bool
}

func prepareNotificationAttempt(ctx context.Context, q *sqlgen.Queries, org ports.ID, row sqlgen.LockOperationNotificationRow) (notificationAttempt, error) {
	key := sqlgen.LastOperationNotificationParams{OrgID: postgresID(org), ChannelID: row.ChannelID, EventID: row.EventID}
	last, err := q.LastOperationNotification(ctx, key)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return notificationAttempt{}, databaseError("could not read notification attempt", err)
	}
	next := nextNotificationAttempt(last, row.Active, row.Locked)
	if next.expire {
		if err := requireWrite(q.ExpireOperationNotification(ctx, sqlgen.ExpireOperationNotificationParams{
			OrgID: key.OrgID, ID: last.ID,
		})); err != nil {
			return notificationAttempt{}, err
		}
	}
	return next, nil
}

// A zero last row means this channel has never claimed the event.
func nextNotificationAttempt(last sqlgen.LastOperationNotificationRow, active, locked bool) notificationAttempt {
	pending := last.Outcome == "pending"
	if last.Attempt != 0 {
		if last.Outcome == "delivered" || !last.RetryAt.Valid {
			return notificationAttempt{}
		}
		// A live claim can still be acknowledged even after the channel changes.
		if delay := last.RetryAt.Time.Sub(last.DbNow.Time); delay > 0 && (pending || active) {
			return notificationAttempt{delay: delay}
		}
	}
	if !active || last.Attempt >= maxNotificationAttempts {
		return notificationAttempt{expire: pending}
	}
	if locked {
		// Expiry clears retry_at. With attempts left, only expire the old
		// claim in the transaction that can also claim its successor.
		return notificationAttempt{delay: time.Minute}
	}
	return notificationAttempt{attempt: last.Attempt + 1, expire: pending}
}

func notificationSettlement(delivery OperationNotification, result NotificationResult) sqlgen.FinishOperationNotificationParams {
	params := sqlgen.FinishOperationNotificationParams{
		OrgID: postgresID(delivery.Organization), ID: postgresID(delivery.Delivery), Outcome: "failed",
		FailureCode: result.FailureCode,
	}
	if result.Outcome == runtime.OutcomeObserved {
		params.Outcome = "delivered"
		params.FailureCode = ""
	} else if result.Retry && delivery.Attempt < maxNotificationAttempts {
		params.DelaySeconds = 10
		if delivery.Attempt == 2 {
			params.DelaySeconds = 60
		}
		params.DelaySeconds = max(params.DelaySeconds, result.RetryAfterSeconds)
	}
	return params
}

// FinishOperationNotification fences late acknowledgements by attempt ID and
// lease expiry. Transport failures never change the original operation result.
func (s *Store) FinishOperationNotification(ctx context.Context, delivery OperationNotification, result NotificationResult) (time.Duration, error) {
	params := notificationSettlement(delivery, result)
	err := s.inWorkerTx(ctx, delivery.Organization, func(_ pgx.Tx, q *sqlgen.Queries) error {
		count, err := q.FinishOperationNotification(ctx, params)
		if err != nil {
			return databaseError("could not settle operation notification", err)
		}
		if count != 1 {
			return ErrFenceLost
		}
		return nil
	})
	return time.Duration(params.DelaySeconds) * time.Second, err
}
