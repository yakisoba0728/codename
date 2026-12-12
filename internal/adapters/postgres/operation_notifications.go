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
)

const maxNotificationAttempts = 3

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
	// Queueing is immutable even if the operation has since finished.
	if strings.HasSuffix(row.EventType, ".queued") {
		phase = model.OperationQueued
	} else if phase == model.OperationPartiallyApplied {
		phase = model.OperationFailed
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
		row, err := q.LockOperationNotification(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return databaseError("could not lock operation notification", err)
		}
		last := sqlgen.LastOperationNotificationParams{OrgID: key.OrgID, ChannelID: row.ChannelID, EventID: row.EventID}
		var attempt int32
		attempt, delay, err = nextNotificationAttempt(ctx, q, last)
		if err != nil || attempt == 0 || !row.Active {
			return err
		}
		if row.Locked {
			delay = time.Minute
			return nil
		}
		scope := model.ScopeRef{InstallationID: s.installation, OrganizationID: ref.OrganizationID}
		notice, ok := operationNotificationEvent(scope, row)
		if !ok {
			return nil
		}
		data, err := json.Marshal(notice.Payload.Data)
		if err != nil {
			return err
		}
		if err := q.RecordNotificationEvent(ctx, sqlgen.RecordNotificationEventParams{
			OrgID: key.OrgID, ID: row.EventID, ProjectID: row.ProjectID, EnvironmentID: row.EnvironmentID,
			EventType: row.EventType, Source: notice.Payload.Source, OccurredAt: row.OccurredAt, Payload: data,
		}); err != nil {
			return databaseError("could not record notification event", err)
		}
		claim, err := q.ClaimOperationNotification(ctx, sqlgen.ClaimOperationNotificationParams{
			OrgID: key.OrgID, ChannelID: row.ChannelID, EventID: row.EventID, Attempt: attempt,
		})
		if err != nil {
			return databaseError("could not claim operation notification", err)
		}
		result = OperationNotification{Organization: ref.OrganizationID, Delivery: claim.ID.Bytes, Attempt: attempt,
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

func nextNotificationAttempt(ctx context.Context, q *sqlgen.Queries, key sqlgen.LastOperationNotificationParams) (int32, time.Duration, error) {
	last, err := q.LastOperationNotification(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return 1, 0, nil
	}
	if err != nil {
		return 0, 0, databaseError("could not read notification attempt", err)
	}
	if last.Outcome == "delivered" || !last.RetryAt.Valid {
		return 0, 0, nil
	}
	if delay := last.RetryAt.Time.Sub(last.DbNow.Time); delay > 0 {
		return 0, delay, nil
	}
	if last.Outcome == "pending" {
		if err := requireWrite(q.ExpireOperationNotification(ctx, sqlgen.ExpireOperationNotificationParams{
			OrgID: key.OrgID, ID: last.ID,
		})); err != nil {
			return 0, 0, err
		}
	}
	if last.Attempt >= maxNotificationAttempts {
		return 0, 0, nil
	}
	return last.Attempt + 1, 0, nil
}

// FinishOperationNotification fences late acknowledgements by attempt ID and
// lease expiry. Transport failures never change the original operation result.
func (s *Store) FinishOperationNotification(ctx context.Context, delivery OperationNotification, delivered, retry bool) (time.Duration, error) {
	params := sqlgen.FinishOperationNotificationParams{
		OrgID: postgresID(delivery.Organization), ID: postgresID(delivery.Delivery), Outcome: "failed",
	}
	if delivered {
		params.Outcome = "delivered"
	} else if retry && delivery.Attempt < maxNotificationAttempts {
		params.DelaySeconds = 10
		if delivery.Attempt == 2 {
			params.DelaySeconds = 60
		}
	}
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
