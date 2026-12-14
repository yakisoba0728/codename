package postgres

import (
	"context"
	"errors"

	"github.com/codename-dev/codename/internal/domain/supply/preview"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ResolvePreviewSecrets returns the runtime secret versions a preview group
// binds for the required keys, and the required keys that have none. It reads
// only the group's dedicated variables environment: project-scope refs, the
// template application's environment and every other environment are never
// consulted (SEC-REQ-019, rulings/pr-previews-v04.md §8).
func (s *Store) ResolvePreviewSecrets(ctx context.Context, installation ports.ID, actor ports.Principal,
	organization, group ports.ID, required []string) ([]ports.PreviewSecretRef, []string, error) {
	scope, err := model.NewTenantScope(actor, work.ScopeOrganization, model.ScopeRef{
		InstallationID: installation, OrganizationID: organization,
	})
	if err != nil {
		return nil, nil, errcode.RES001
	}
	var refs []ports.PreviewSecretRef
	var missing []string
	err = s.InTenantTx(ctx, scope, ports.ReadOnly, func(_ context.Context, tx ports.TenantTx) error {
		var err error
		refs, missing, err = tx.(*tenantTx).resolvePreviewSecrets(ctx, group, required)
		return err
	})
	return refs, missing, err
}

func (db *tenantTx) resolvePreviewSecrets(ctx context.Context, group ports.ID,
	required []string) ([]ports.PreviewSecretRef, []string, error) {
	placement, err := db.queries.ReadPreviewVariablesPlacement(ctx, sqlgen.ReadPreviewVariablesPlacementParams{
		OrgID: db.org(), ID: postgresID(group),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, errcode.REQ006
	}
	if err != nil {
		return nil, nil, databaseError("could not read preview variables placement", err)
	}
	if preview.ValidVariablesEnvironment(
		preview.Placement[pgtype.UUID]{Project: placement.ApplicationProjectID, Environment: placement.ApplicationEnvironmentID},
		preview.Placement[pgtype.UUID]{Project: placement.VariablesProjectID, Environment: placement.VariablesEnvironmentID, Name: placement.VariablesName},
	) != nil {
		return nil, nil, errcode.WithDetail(errcode.REQ006,
			"프리뷰 변수 환경은 템플릿 애플리케이션과 같은 프로젝트의 전용 환경이어야 합니다. 템플릿 앱의 환경이나 preview-pr-* 환경은 쓸 수 없습니다.")
	}
	rows, err := db.queries.ReadPreviewSecrets(ctx, sqlgen.ReadPreviewSecretsParams{
		OrgID: db.org(), ID: postgresID(group), Keys: required,
	})
	if err != nil {
		return nil, nil, databaseError("could not read preview secrets", err)
	}
	refs := make([]ports.PreviewSecretRef, 0, len(rows))
	available := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.VersionNo <= 0 {
			return nil, nil, errcode.PLATFORM001
		}
		available = append(available, row.SecretKey)
		refs = append(refs, ports.PreviewSecretRef{
			Key: row.SecretKey, Generation: work.Generation(row.VersionNo),
			Binding: ports.SecretVersionRef{SecretID: row.SecretID.Bytes, VersionID: row.VersionID.Bytes, Purpose: "runtime"},
		})
	}
	return refs, preview.MissingRequired(required, available), nil
}
