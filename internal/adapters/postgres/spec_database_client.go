package postgres

import (
	"context"
	"encoding/json"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
)

// A rollback or a restart may select a revision older than the application.
// Never let it rejoin a bridge that the current declaration has left. Both
// the worker and the signer check live membership before authorizing work.
// Use the placement scope shared by the rollout, signer and scale queries.
const dockerRevisionNetwork = `
  (NOT coalesce(revision.immutable_spec->'services'->service.name::text->'env' ? 'CODENAME_COMPOSE_PROJECT',false)
   OR (placement.server_pin IS NOT NULL AND placement.desired_replicas=1
       AND service.spec->'env'->>'CODENAME_COMPOSE_PROJECT'
           = revision.immutable_spec->'services'->service.name::text->'env'->>'CODENAME_COMPOSE_PROJECT'))
  AND (NOT coalesce(revision.immutable_spec->'services'->service.name::text->'env' ? 'CODENAME_POSTGRESQL_APPLICATION',false)
   OR (placement.server_pin IS NOT NULL AND placement.desired_replicas=1
       AND service.availability='replicated'
       AND service.spec->'env' = revision.immutable_spec->'services'->service.name::text->'env'
       AND service.spec->'secretDelivery'->>'POSTGRES_PASSWORD'='file'
       AND EXISTS (
           SELECT FROM applications db
           WHERE (db.org_id,db.project_id,db.environment_id)=(placement.org_id,placement.project_id,placement.environment_id)
             AND db.id<>placement.application_id AND db.archived_at IS NULL
             AND db.id::text=service.spec->'env'->>'CODENAME_POSTGRESQL_APPLICATION'
             AND db.spec->'services'->'postgresql'->'env'->'POSTGRES_PASSWORD'=service.spec->'env'->'POSTGRES_PASSWORD'
             AND db.spec->'placements'->0->>'groupRef'=placement.group_id::text
             AND db.spec->'placements'->0->'scheduling'->>'serverRef'=placement.server_pin::text
       )))`

// Check a whole change set as well as the persisted applications. The same
// check is rerun under the environment configuration lock when applying.
func uniqueDatabaseClients(docs []plans.SpecificationDocument) bool {
	seen := make(map[work.ID]bool)
	for _, doc := range docs {
		if doc.Kind != "Application" {
			continue
		}
		var spec specApplication
		if json.Unmarshal(doc.Spec, &spec) != nil {
			return false
		}
		for _, svc := range spec.Services {
			raw, ok := svc.Env[work.DatabaseApplicationKey]
			if !ok {
				continue
			}
			var id work.ID
			if json.Unmarshal(raw, &id) != nil || id == (work.ID{}) || seen[id] {
				return false
			}
			seen[id] = true
		}
	}
	return true
}

func (tx *tenantTx) reviewDatabaseClient(ctx context.Context, name string, client work.ID, app specApplication, raw map[string]json.RawMessage) error {
	for service, svc := range app.Services {
		if _, ok := svc.Env[work.DatabaseApplicationKey]; !ok {
			continue
		}
		profile, ok := work.DockerStackSpec(name, service, raw[service])
		if !ok || profile.Database == "" || len(app.Services) != 1 || len(app.Placements) != 1 {
			return errcode.REQ006
		}
		database, err := work.ParseID(profile.Database)
		if err != nil || database == client {
			return errcode.REQ006
		}
		instance, err := tx.databaseLinkTarget(ctx, database, client)
		if err != nil {
			return err
		}
		if !databaseClientMatches(app.Placements[0], service, svc, instance) {
			return errcode.WithDetail(errcode.REQ006, "PostgreSQL과 같은 서버와 그룹의 단일 앱에 해당 DB 파일 비밀을 연결하세요.")
		}
		return tx.reviewDatabasePassword(ctx, instance.Password)
	}
	return nil
}

func databaseClientMatches(p specPlacement, name string, svc specService, instance managedpg.Instance) bool {
	var password struct{ SecretRef work.ID }
	return p.Service == name && p.Replicas == 1 && p.Scheduling.ServerRef == instance.Server && p.GroupRef == instance.GroupRef &&
		len(p.Scheduling.Require) == 0 && svc.Availability == "replicated" && len(svc.Volumes) == 0 &&
		json.Unmarshal(svc.Env[work.DatabasePasswordKey], &password) == nil && password.SecretRef == instance.Password
}

// The reference must resolve to a managed database in this exact environment.
// A second consumer would let unrelated applications talk over the DB bridge.
func (tx *tenantTx) databaseLinkTarget(ctx context.Context, database, client work.ID) (managedpg.Instance, error) {
	ref := tx.session.scope.Ref()
	var name string
	var spec json.RawMessage
	var busy bool
	err := tx.raw.QueryRow(ctx, `
 SELECT db.name,db.spec,EXISTS (
  SELECT FROM applications app
  CROSS JOIN LATERAL jsonb_each(app.spec->'services') AS svc(name,body)
  WHERE (app.org_id,app.project_id,app.environment_id)=(db.org_id,db.project_id,db.environment_id)
    AND app.archived_at IS NULL AND app.id IS DISTINCT FROM $5
    AND svc.body->'env'->>'CODENAME_POSTGRESQL_APPLICATION'=db.id::text
 )
 FROM applications db
 WHERE (db.org_id,db.project_id,db.environment_id,db.id)=($1,$2,$3,$4)
   AND db.archived_at IS NULL`, tx.org(), postgresID(ref.ProjectID), postgresID(ref.EnvironmentID), postgresID(database), postgresID(client)).Scan(&name, &spec, &busy)
	if err != nil {
		return managedpg.Instance{}, errorsOrNotFoundCode(err, "could not review the requested PostgreSQL client")
	}
	instance, valid := managedpg.Inspect(name, spec)
	if !valid {
		return managedpg.Instance{}, errcode.REQ006
	}
	if busy {
		return managedpg.Instance{}, errcode.WithDetail(errcode.PLAN003, "이미 다른 앱에 연결된 데이터베이스입니다. 기존 바인딩을 해제하고 재배포하세요.")
	}
	return instance, nil
}
