package ports

import (
	"context"
	"encoding/json"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

type HierarchyReader interface {
	MemberOrganizations(context.Context, Principal) ([]work.ID, error)
	ReadHierarchy(context.Context, HierarchyQuery) ([]HierarchyRecord, error)
}

type HierarchyQuery struct {
	Scope     model.ScopeRef
	Kind      string
	ID, After work.ID
	Limit     int32
}

type HierarchyRecord struct {
	ID                   work.ID
	Name                 string
	Generation, Version  int64
	CreatedAt, UpdatedAt time.Time
	AIWriteDisabled      bool
	// Populated only for a human viewing their own current organization.
	MembershipRole                 string
	ReadProject                    work.ID
	Protected                      bool
	MutableKeys, ConfirmationRisks []string
	Spec                           json.RawMessage
	Phase                          string
	ObservedGeneration             int64
	// Retained lists an application's failed candidates still kept on their
	// targets, and RetainedAt when its rollout last observed a stage.
	Retained   []RetainedInstance
	RetainedAt time.Time
	// Placements maps an application's declared placement names to their
	// server-assigned IDs.
	Placements   map[string]work.ID
	Services     []ServiceObservation
	GitTrigger   *ApplicationGitTrigger
	PreviewGroup json.RawMessage
}

// ApplicationGitTrigger is tied to the approved head for this application.
// A deferred head has no operation until the previous change settles.
type ApplicationGitTrigger struct {
	Commit    string
	Deferred  bool
	Operation work.ID
	Phase     model.OperationPhase
}

// ServiceObservation summarizes current, independently signed slot samples.
type ServiceObservation struct {
	Name                    string
	ObservedAt              time.Time
	ReadyReplicas, Restarts int
	LastExitCode            *int
	OOMKilled               bool
}

// RetainedInstance is a failed candidate a target keeps until it is retired.
// HasOrdinal is false for an element recorded before ordinals were kept.
type RetainedInstance struct {
	Revision, Operation work.ID
	Ordinal             uint64
	HasOrdinal          bool
}
