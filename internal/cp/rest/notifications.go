package rest

import (
	"context"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/ports"
)

func (s *strictServer) getNotification(ctx context.Context, req server.GetNotificationRequestObject) (server.GetNotificationResponseObject, error) {
	scope, err := s.edgeScope(ctx, req.OrgId, server.UID{}, server.UID{})
	if err != nil {
		return nil, err
	}
	row, err := edgeGet(ctx, s.deps.Edge, scope, req.NotificationId, s.deps.Edge.Inventory.Notifications)
	if err != nil {
		return nil, err
	}
	body, err := notificationView(row)
	if err != nil {
		return nil, err
	}
	version, err := edgeVersion(body)
	return server.GetNotification200JSONResponse{Body: body, Headers: server.GetNotification200ResponseHeaders{
		ETag: edgeETag(version),
	}}, err
}

func (s *strictServer) listNotification(ctx context.Context, req server.ListNotificationRequestObject) (server.ListNotificationResponseObject, error) {
	scope, err := s.edgeScope(ctx, req.OrgId, server.UID{}, server.UID{})
	if err != nil {
		return nil, err
	}
	items, next, err := edgePage(ctx, s.deps.Edge, "listNotification", ports.EdgeQuery{Scope: scope},
		req.Params.PageSize, req.Params.PageToken, s.deps.Edge.Inventory.Notifications, notificationView)
	return server.ListNotification200JSONResponse{Items: items, NextPageToken: next}, err
}

func notificationView(row ports.EdgeNotification) (server.NotificationSummary, error) {
	body := server.NotificationSummary{
		Uid: server.UID(row.ID), Name: row.Name, EventTypes: row.EventTypes,
		Enabled: &row.Enabled, Generation: &row.Generation, LastDeliveryAt: row.LastDelivery,
	}
	if row.Outcome != "" {
		body.LastDeliveryStatus = new(server.NotificationSummaryLastDeliveryStatus(row.Outcome))
	}
	if count := min(len(row.RecentDeliveries), ports.NotificationDeliveryHistoryLimit); count > 0 {
		history := make([]server.NotificationDeliveryAttempt, 0, count)
		for _, delivery := range row.RecentDeliveries[:count] {
			item := server.NotificationDeliveryAttempt{
				EventId: server.UID(delivery.EventID), OperationRef: optionalUID(delivery.OperationID), EventType: delivery.EventType,
				Attempt: delivery.Attempt, AttemptedAt: delivery.AttemptedAt,
				Status: server.NotificationDeliveryAttemptStatus(delivery.Status),
			}
			if delivery.FailureCode != "" && delivery.Status != "delivered" {
				item.FailureCode = new(delivery.FailureCode)
			}
			if delivery.Status == "failed" && row.Enabled {
				item.NextRetryAt = delivery.NextRetryAt
			}
			history = append(history, item)
		}
		body.RecentDeliveries = &history
	}
	return body, nil
}
