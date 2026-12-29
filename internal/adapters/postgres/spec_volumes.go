package postgres

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

// A batch can add multiple applications before any of their mounts exist.
// Review this invariant again while holding the environment configuration lock.
func uniqueSpecClaims(docs []plans.SpecificationDocument) bool {
	claims := make(map[work.ID]bool)
	for _, doc := range docs {
		if doc.Kind != "Application" {
			continue
		}
		var app specApplication
		if json.Unmarshal(doc.Spec, &app) != nil {
			return false
		}
		for _, service := range app.Services {
			for _, mount := range service.Volumes {
				if mount.ClaimRef == (work.ID{}) || claims[mount.ClaimRef] {
					return false
				}
				claims[mount.ClaimRef] = true
			}
		}
	}
	return true
}

func singleWriterPlacement(app specApplication, name string) (specPlacement, bool) {
	service := app.Services[name]
	if service.Availability != "stateful" && service.Availability != "singleton" || len(service.Volumes) > 16 {
		return specPlacement{}, false
	}
	var selected specPlacement
	for _, p := range app.Placements {
		if p.Service != name {
			continue
		}
		if selected.GroupRef != (work.ID{}) || p.GroupRef == (work.ID{}) || p.Scheduling.ServerRef == (work.ID{}) ||
			p.Replicas != 1 || len(p.Scheduling.Require) != 0 {
			return specPlacement{}, false
		}
		selected = p
	}
	for i, mount := range service.Volumes {
		if mount.ReadOnly || !runtime.ValidMountPath(mount.MountPath) ||
			slices.ContainsFunc(service.Volumes[:i], func(prev specMount) bool {
				return runtime.MountPathsOverlap(prev.MountPath, mount.MountPath)
			}) {
			return specPlacement{}, false
		}
	}
	return selected, selected.GroupRef != (work.ID{})
}

func (tx *tenantTx) reviewVolumeBindings(ctx context.Context, doc plans.SpecificationDocument, row ports.DeclarationRecord, app specApplication) error {
	instance, managed := managedpg.Inspect(doc.Name, doc.Spec)
	if previous, wasManaged := managedpg.Inspect(doc.Name, row.Spec); wasManaged && (!managed || previous != instance) {
		// Editing a file secret does not change an initialized database role.
		// Preserve its original claim, login and catalog pin.
		return errcode.PLAN003
	}
	for name, service := range app.Services {
		_, stack := service.Env[work.ComposeProjectKey]
		if stack {
			if err := tx.reviewStackService(ctx, doc, row, app, name); err != nil {
				return err
			}
		}
		if err := tx.reviewServiceMounts(ctx, row.ID, app, name, service, managed); err != nil {
			return err
		}
	}
	if managed {
		return tx.reviewDatabasePassword(ctx, instance.Password)
	}
	return nil
}

func (tx *tenantTx) reviewServiceMounts(ctx context.Context, appID work.ID, app specApplication, name string, service specService, managed bool) error {
	if len(service.Volumes) == 0 {
		return nil
	}
	p, ok := singleWriterPlacement(app, name)
	if !ok || service.hasSecret() && !managed {
		return errcode.WithDetail(errcode.REQ006, "쓰기 볼륨에는 서버에 고정된 단일 배치가 필요합니다. 파일 비밀은 관리형 PostgreSQL 프로필에서만 사용할 수 있습니다.")
	}
	for _, mount := range service.Volumes {
		if err := tx.reviewVolumeOwner(ctx, appID, name, p, mount); err != nil {
			return err
		}
	}
	return nil
}

func (s specService) hasSecret() bool {
	for _, v := range s.Env {
		if len(v) > 0 && v[0] == '{' {
			return true
		}
	}
	return false
}

func (tx *tenantTx) reviewVolumeOwner(ctx context.Context, app work.ID, service string, p specPlacement, mount specMount) error {
	ref := tx.session.scope.Ref()
	var valid bool
	err := tx.raw.QueryRow(ctx, `
SELECT EXISTS (
    SELECT FROM volume_claims v
    JOIN targets t ON (t.org_id,t.server_id,t.runtime)=(v.org_id,v.server_id,'docker')
    JOIN placement_group_targets m ON (m.org_id,m.target_id)=(t.org_id,t.id)
    WHERE (v.org_id,v.project_id,v.environment_id,v.id)=($1,$2,$3,$4)
      AND v.access_mode='ReadWriteOnce' AND v.server_id=$5 AND m.group_id=$6
      AND NOT EXISTS (
          SELECT FROM service_volume_mounts a
          JOIN services s ON (s.org_id,s.id)=(a.org_id,a.service_id)
          WHERE (a.org_id,a.claim_id)=(v.org_id,v.id)
            AND (s.application_id,s.name::text,a.mount_path) IS DISTINCT FROM ($7::uuid,$8::text,$9::text)
      )
)`, tx.org(), postgresID(ref.ProjectID), postgresID(ref.EnvironmentID), postgresID(mount.ClaimRef),
		postgresID(p.Scheduling.ServerRef), postgresID(p.GroupRef), postgresID(app), service, mount.MountPath).Scan(&valid)
	if err != nil {
		return databaseError("could not verify the single writer volume", err)
	}
	if !valid {
		return errcode.WithDetail(errcode.REQ006, "같은 환경에서 사용 중이지 않은 볼륨과 그 서버가 속한 Docker 배치 그룹을 선택하세요.")
	}
	return nil
}

func (tx *tenantTx) reviewDatabasePassword(ctx context.Context, password work.ID) error {
	ref := tx.session.scope.Ref()
	var valid bool
	err := tx.raw.QueryRow(ctx, `
SELECT EXISTS (
    SELECT FROM secret_refs secret
    JOIN LATERAL (
        SELECT purpose, revoked_at FROM secret_versions v
        WHERE (v.org_id,v.secret_id)=(secret.org_id,secret.id)
        ORDER BY v.version_no DESC LIMIT 1
    ) latest ON latest.purpose='runtime' AND latest.revoked_at IS NULL
    WHERE (secret.org_id,secret.project_id,secret.environment_id,secret.id)=($1,$2,$3,$4)
      AND secret.archived_at IS NULL AND NOT secret.needs_review
)`, tx.org(), postgresID(ref.ProjectID), postgresID(ref.EnvironmentID), postgresID(password)).Scan(&valid)
	if err != nil {
		return databaseError("could not verify the database password reference", err)
	}
	if !valid {
		return errcode.SECRET001
	}
	return nil
}
