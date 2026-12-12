package journal

import (
	"context"
	"errors"
	"strconv"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/workcodec"
)

func (j *Journal) AppliedResources(ctx context.Context) ([]work.ResourceRef, error) {
	rows, err := j.db.QueryContext(ctx, `
SELECT a.id, a.generation, r.body FROM applied_resource a
JOIN effect e ON e.operation = a.operation AND e.step = a.step
JOIN receipt r ON r.counter = e.receipt
ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var resources []work.ResourceRef
	for rows.Next() {
		var id string
		var body []byte
		var ref work.ResourceRef
		if err := rows.Scan(&id, &ref.Generation, &body); err != nil {
			return nil, err
		}
		resource, err := work.ParseID(id)
		if err != nil {
			return nil, err
		}
		receipt := new(workcodec.Receipt)
		if err := workcodec.Decode(body, receipt); err != nil {
			return nil, err
		}
		ref.ID, ref.Fence = resource, work.ResourceFence(receipt.ResourceFence)
		resources = append(resources, ref)
	}
	return resources, errors.Join(rows.Err(), rows.Close())
}

// WorkloadScope is one live workload whose scope came from the signed
// EnsureRevision that the journal committed as completed.
type WorkloadScope struct {
	Resource, Revision, Application, Service work.ID
	RestartOrdinal                           uint64
}

// WorkloadScopes lists the applied revisions that carry an application scope.
// Keep following a serving predecessor during verification. A legacy row
// without its signed application and service never opens a source.
func (j *Journal) WorkloadScopes(ctx context.Context) ([]WorkloadScope, error) {
	rows, err := j.db.QueryContext(ctx, `
SELECT id, revision, ordinal, application, service FROM docker_log_scope
JOIN (SELECT id, revision, ordinal FROM applied_resource
      UNION SELECT id, revision, ordinal FROM docker_predecessor)
USING (id, revision, ordinal) ORDER BY id, revision, ordinal`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var scopes []WorkloadScope
	for rows.Next() {
		var resource, revision, ordinal, application, service string
		if err := rows.Scan(&resource, &revision, &ordinal, &application, &service); err != nil {
			return nil, err
		}
		scope, err := workloadScope(resource, revision, ordinal, application, service)
		if err != nil {
			return nil, err
		}
		scopes = append(scopes, scope)
	}
	return scopes, errors.Join(rows.Err(), rows.Close())
}

func workloadScope(resource, revision, ordinal, application, service string) (scope WorkloadScope, err error) {
	var errs [5]error
	scope.Resource, errs[0] = work.ParseID(resource)
	scope.Revision, errs[1] = work.ParseID(revision)
	scope.Application, errs[2] = work.ParseID(application)
	scope.RestartOrdinal, errs[3] = strconv.ParseUint(ordinal, 10, 64)
	scope.Service, errs[4] = work.ParseID(service)
	if errors.Join(errs[:]...) != nil {
		return WorkloadScope{}, workcodec.ErrJournalDiverged
	}
	return scope, nil
}
