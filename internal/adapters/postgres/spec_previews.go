package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/domain/supply/preview"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type previewSettings struct {
	ApplicationRef, SourceRef, PlacementGroupRef, VariablesEnvironmentRef work.ID
	TTLSeconds, MaxActive                                                 int32
	Enabled, AutoDeploy                                                   bool
	RuntimeKeys                                                           []string
}

func previewSettingsDescription(raw json.RawMessage) string {
	var s previewSettings
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	if !s.Enabled {
		return "disabled"
	}
	return fmt.Sprintf("autoDeploy=%t source=%s group=%s variables=%s ttl=%ds max=%d runtimeKeys=[%s]",
		s.AutoDeploy, s.SourceRef, s.PlacementGroupRef, s.VariablesEnvironmentRef, s.TTLSeconds, s.MaxActive, strings.Join(s.RuntimeKeys, ","))
}

// Review against live dependencies. Never let a second document replace a
// template or group with a different definition under the approved preview.
func independentPreviewChanges(changes []specChange) bool {
	var previews, dependencies bool
	for _, change := range changes {
		if change.change == "" {
			continue
		}
		switch change.document.Kind {
		case "PreviewGroup":
			previews = true
		case "Application", "PlacementGroup":
			dependencies = true
		}
	}
	return !previews || !dependencies
}

func (s previewSettings) accepts(app specApplication) bool {
	if app.Source.Git == nil || app.Source.Git.SourceRef != s.SourceRef || app.Build.RegistryRef == (work.ID{}) ||
		app.Build.Strategy != "dockerfile" || len(app.Build.Secrets) != 0 || len(app.Services) != 1 || len(app.Placements) != 1 {
		return false
	}
	placement := app.Placements[0]
	service, found := app.Services[placement.Service]
	return found && placement.GroupRef != s.PlacementGroupRef && service.Type == "web" &&
		service.Availability == "replicated" && service.Image == "" && len(service.Build.Secrets) == 0 &&
		len(service.Volumes) == 0 && len(service.Ports) == 1 && service.Ports[0].Protocol == "http"
}

func (tx *tenantTx) checkPreviewTemplate(ctx context.Context, application work.ID, app specApplication) error {
	g, err := tx.queries.ReadApplicationPreview(ctx, sqlgen.ReadApplicationPreviewParams{OrgID: tx.org(), ApplicationID: postgresID(application)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return databaseError("could not check the preview template", err)
	}
	settings := previewSettings{SourceRef: g.SourceID.Bytes, PlacementGroupRef: g.PlacementGroupID.Bytes}
	if g.Enabled && !settings.accepts(app) {
		return errcode.RES002
	}
	return nil
}

func (tx *tenantTx) validatePreviewGroup(ctx context.Context, doc plans.SpecificationDocument, current ports.DeclarationRecord) error {
	if tx.session.scope.Subject().Kind() != model.SubjectHuman {
		return errcode.AUTH002
	}
	var s previewSettings
	if json.Unmarshal(doc.Spec, &s) != nil || !s.validLimits() {
		return errcode.REQ006
	}
	if current.Generation != 0 {
		var previous previewSettings
		if json.Unmarshal(current.Spec, &previous) != nil || previous.ApplicationRef != s.ApplicationRef || previous.SourceRef != s.SourceRef {
			return errcode.RES002
		}
		if !s.Enabled {
			// Pausing must still work if the previously granted placement or
			// Git reference is no longer usable. Nothing else may change.
			if s.AutoDeploy || s.TTLSeconds != previous.TTLSeconds || s.MaxActive != previous.MaxActive || !s.sameInputs(previous) {
				return errcode.REQ006
			}
			return nil
		}
		if previous.Enabled && (previous.AutoDeploy != s.AutoDeploy || !s.sameInputs(previous)) {
			return errcode.RES002
		}
		if err := tx.previewCapacity(ctx, current.ID, s.MaxActive); err != nil {
			return err
		}
	} else if !s.Enabled {
		return errcode.REQ006
	}
	return tx.validatePreviewTemplate(ctx, doc.Name, s)
}

func (s previewSettings) validLimits() bool {
	return s.MaxActive >= 1 && s.MaxActive <= 100 && s.TTLSeconds >= 3600 && s.TTLSeconds <= 2592000 &&
		ports.ValidPreviewRuntimeKeys(s.RuntimeKeys) && (!s.Enabled || s.AutoDeploy || len(s.RuntimeKeys) == 0)
}

func (s previewSettings) sameInputs(other previewSettings) bool {
	return s.PlacementGroupRef == other.PlacementGroupRef && s.VariablesEnvironmentRef == other.VariablesEnvironmentRef &&
		slices.Equal(s.RuntimeKeys, other.RuntimeKeys)
}

func (tx *tenantTx) validatePreviewTemplate(ctx context.Context, name string, s previewSettings) error {
	ref := tx.session.scope.Ref()
	template, err := tx.queries.PreviewTemplate(ctx, sqlgen.PreviewTemplateParams{
		OrgID: tx.org(), ProjectID: postgresID(ref.ProjectID), EnvironmentID: postgresID(ref.EnvironmentID),
		ApplicationID: postgresID(s.ApplicationRef), Name: name, SourceID: postgresID(s.SourceRef),
		PlacementGroupID: postgresID(s.PlacementGroupRef), VariablesEnvironmentID: postgresID(s.VariablesEnvironmentRef),
	})
	if err != nil {
		return errorsOrNotFoundCode(err, "could not verify the preview template")
	}
	if template.Busy {
		return errcode.RES002
	}
	application := preview.Placement[work.ID]{Project: ref.ProjectID, Environment: ref.EnvironmentID}
	variables := preview.Placement[work.ID]{Project: ref.ProjectID, Environment: s.VariablesEnvironmentRef, Name: template.VariablesName}
	var app specApplication
	if preview.ValidVariablesEnvironment(application, variables) != nil || json.Unmarshal(template.Spec, &app) != nil || !s.accepts(app) {
		return errcode.REQ006
	}
	if _, err := preview.Hostname(math.MaxInt32, name, "preview.example.com"); err != nil {
		return errcode.REQ006
	}
	return nil
}

func (tx *tenantTx) previewCapacity(ctx context.Context, group work.ID, limit int32) error {
	count, err := tx.queries.CountActivePreviews(ctx, sqlgen.CountActivePreviewsParams{OrgID: tx.org(), GroupID: postgresID(group)})
	return specDependency(count > int64(limit), err)
}

func (tx *tenantTx) writePreviewGroup(ctx context.Context, change specChange, group work.ID) error {
	var s previewSettings
	if json.Unmarshal(change.document.Spec, &s) != nil {
		return errcode.PLATFORM001
	}
	if err := tx.queries.ScheduleDispatchOrg(ctx, tx.org()); err != nil {
		return databaseError("could not schedule preview maintenance", err)
	}
	if change.current.Generation == 0 {
		return configurationWrite(tx.queries.CreatePreviewGroup(ctx, sqlgen.CreatePreviewGroupParams{
			OrgID: tx.org(), ID: postgresID(group), ProjectID: postgresID(tx.session.scope.Ref().ProjectID), ApplicationID: postgresID(s.ApplicationRef),
			SourceID: postgresID(s.SourceRef), PlacementGroupID: postgresID(s.PlacementGroupRef), VariablesEnvironmentID: postgresID(s.VariablesEnvironmentRef),
			TtlSeconds: s.TTLSeconds, MaxActive: s.MaxActive, AutoDeploy: s.AutoDeploy, RuntimeKeys: append([]string{}, s.RuntimeKeys...),
		}))
	}
	generation, err := tx.queries.LockPreviewSettings(ctx, sqlgen.LockPreviewSettingsParams{OrgID: tx.org(), ID: postgresID(group)})
	if err != nil {
		return errorsOrNotFoundCode(err, "could not lock preview settings")
	}
	if generation != change.current.Generation {
		return errcode.PLAN003
	}
	if s.Enabled {
		if err := tx.previewCapacity(ctx, group, s.MaxActive); err != nil {
			return err
		}
	}
	if err := configurationWrite(tx.queries.UpdatePreviewGroup(ctx, sqlgen.UpdatePreviewGroupParams{
		OrgID: tx.org(), ID: postgresID(group), ApplicationID: postgresID(s.ApplicationRef), BaseGeneration: generation, Enabled: s.Enabled,
		SourceID: postgresID(s.SourceRef), PlacementGroupID: postgresID(s.PlacementGroupRef), VariablesEnvironmentID: postgresID(s.VariablesEnvironmentRef),
		TtlSeconds: s.TTLSeconds, MaxActive: s.MaxActive, AutoDeploy: s.AutoDeploy, RuntimeKeys: append([]string{}, s.RuntimeKeys...),
	})); err != nil {
		return err
	}
	if s.Enabled {
		return nil
	}
	if err := tx.queries.RetireDisabledPreviews(ctx, sqlgen.RetireDisabledPreviewsParams{OrgID: tx.org(), GroupID: postgresID(group)}); err != nil {
		return databaseError("could not retire disabled previews", err)
	}
	return databaseError("could not cancel preview lookups", tx.queries.CancelPreviewLookups(ctx, sqlgen.CancelPreviewLookupsParams{OrgID: tx.org(), GroupID: postgresID(group)}))
}
