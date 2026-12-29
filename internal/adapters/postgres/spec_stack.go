package postgres

import (
	"context"
	"encoding/json"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func (tx *tenantTx) reviewStackService(ctx context.Context, doc plans.SpecificationDocument, row ports.DeclarationRecord, app specApplication, name string) error {
	var raw struct{ Services map[string]json.RawMessage }
	if len(app.Services) != 1 || len(app.Placements) != 1 || json.Unmarshal(doc.Spec, &raw) != nil {
		return errcode.REQ006
	}
	stack, ok := work.DockerStackSpec(doc.Name, name, raw.Services[name])
	if !ok || !stack.Networked() || !validStackDeclaration(app, name, stack) {
		return errcode.REQ006
	}
	p := app.Placements[0]
	if row.Generation != 0 && !sameStackOwner(row.Spec, stack, p) {
		return errcode.PLAN003
	}
	var member bool
	err := tx.raw.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM placement_group_targets m JOIN targets t ON (t.org_id,t.id)=(m.org_id,m.target_id)
		WHERE m.org_id=$1 AND m.group_id=$2 AND t.runtime='docker' AND t.server_id=$3
	)`, tx.org(), postgresID(p.GroupRef), postgresID(p.Scheduling.ServerRef)).Scan(&member)
	if err != nil {
		return databaseError("could not review Compose placement", err)
	}
	if !member {
		return errcode.REQ006
	}
	return nil
}

func validStackDeclaration(app specApplication, name string, stack work.DockerStack) bool {
	p := app.Placements[0]
	s := app.Services[name]
	// The project key is adapter metadata. The remaining environment
	// entries are public variables or authorized file bindings.
	hasSecrets := len(s.Env) > len(stack.Environment)+1
	image, err := validate.RegistryImage(app.Source.Image)
	return err == nil && image.Digest != "" && s.Image == app.Source.Image && len(s.Ports) == 1 && p.Service == name && p.Replicas == 1 &&
		p.Scheduling.ServerRef != (work.ID{}) && len(p.Scheduling.Require) == 0 &&
		((len(s.Volumes) == 0 && s.Availability == "replicated") ||
			(len(s.Volumes) > 0 && !hasSecrets && s.Availability == "stateful"))
}

func sameStackOwner(raw json.RawMessage, stack work.DockerStack, p specPlacement) bool {
	var old specApplication
	if json.Unmarshal(raw, &old) != nil || len(old.Services) != 1 || len(old.Placements) != 1 {
		return false
	}
	before := old.Placements[0]
	var project string
	return before.Service == stack.Service && before.GroupRef == p.GroupRef && before.Scheduling.ServerRef == p.Scheduling.ServerRef &&
		json.Unmarshal(old.Services[stack.Service].Env[work.ComposeProjectKey], &project) == nil && project == stack.Project
}
