package cli

import (
	"context"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

type templateReview struct {
	install    templateInstall
	report     work.TemplateTargetReport
	scope      [3]client.UID
	references templateReferences
}

type templateReferences struct {
	group, server, target, claim     client.Generation
	password, databaseURL, appSecret client.UID
}

func invalidTarget() error { return issue(errcode.CLI001, "template.target", "--target-file") }

func readTemplateTarget(f *planForm) (work.TemplateTargetReport, error) {
	var report work.TemplateTargetReport
	path, _ := f.GetString("target-file")
	if path == "" {
		return report, issue(errcode.CLI001, "required", "--target-file")
	}
	data, err := readRequestFile(path, "--target-file")
	defer clear(data)
	if err != nil || len(data) > 16<<10 || json.Unmarshal(data, &report, json.RejectUnknownMembers(true)) != nil {
		return work.TemplateTargetReport{}, invalidTarget()
	}
	return report, nil
}

// Re-open the pinned snapshot even when a plan was previously accepted.
// Neither the report's own key nor the report alone establishes authority.
func (review *templateReview) verify(now time.Time) (string, error) {
	i := review.install
	c, err := readTemplates(now)
	if err != nil {
		return "", err
	}
	item, err := c.Select(i.item.Name, i.item.Version, i.item.Digest)
	if err != nil || !item.AcceptsImage(i.image) {
		return "", issue(errcode.CLI001, "template.pin", "--template-digest")
	}
	fp, err := review.report.Verify(now)
	obs := review.report.Observation
	if err != nil || client.UID(obs.Organization) != review.scope[0] {
		return "", invalidTarget()
	}
	if !item.Matches(obs) {
		return "", issue(errcode.CLI001, "template.resources", "--target-file")
	}
	return fp, nil
}

func (review *templateReview) inspect(ctx context.Context, l workloadLookup, now time.Time) (templateReferences, error) {
	var refs templateReferences
	fp, err := review.verify(now)
	if err != nil {
		return refs, err
	}
	if err = review.checkAgent(ctx, l, fp); err != nil {
		return refs, err
	}
	if err = review.checkPlacement(ctx, l, &refs); err != nil {
		return refs, err
	}
	if err = review.install.checkInputs(ctx, l, &refs); err != nil {
		return refs, err
	}
	return refs, nil
}

func readTemplateOrg[T any](ctx context.Context, l workloadLookup, action string, id client.UID) (T, error) {
	res, err := callRead(ctx, l.api, action, []client.UID{l.ids[0], id}, map[string]any{"Accept-Language": l.lang})
	if err != nil {
		var zero T
		return zero, executionError(err)
	}
	return reviewedResource[T](res, l.guard)
}

func (review *templateReview) checkAgent(ctx context.Context, l workloadLookup, fp string) error {
	obs := review.report.Observation
	agent, err := readTemplateOrg[client.Agent](ctx, l, "getAgent", client.UID(obs.Agent))
	if err != nil {
		return err
	}
	m, status := agent.Metadata, agent.Status
	if agent.Kind != "Agent" || m.Org != l.ids[0] || m.Uid != client.UID(obs.Agent) || m.Generation < 1 ||
		uint64(m.Generation) != obs.Enrollment || agent.Spec.TargetRef != (client.TargetRef{Kind: "Server", Uid: review.install.server}) ||
		status == nil || status.Phase != client.CommonPhaseUnknown || status.IdentityQuarantine != nil ||
		status.Fingerprint == nil || *status.Fingerprint != fp || status.CertificateExpiresAt == nil ||
		!status.CertificateExpiresAt.Equal(obs.Expires) {
		return invalidTarget()
	}
	return nil
}

func (review *templateReview) checkPlacement(ctx context.Context, l workloadLookup, refs *templateReferences) error {
	i, obs := review.install, review.report.Observation
	target, err := readTemplateOrg[client.Target](ctx, l, "getTarget", client.UID(obs.Target))
	if err != nil {
		return err
	}
	if target.Kind != "Target" || !l.templateObject(target.Metadata, client.UID(obs.Target)) ||
		target.Spec.Runtime != "docker" || target.Spec.ServerRef == nil || *target.Spec.ServerRef != i.server || target.Spec.ClusterRef != nil ||
		target.Status == nil || !readyForTemplate(target.Status.Phase) || !i.capable(target.Status.Capabilities) {
		return invalidTarget()
	}
	refs.target = target.Metadata.Generation
	server, err := readTemplateOrg[client.Server](ctx, l, "getServer", i.server)
	if err != nil {
		return err
	}
	if server.Kind != "Server" || !l.templateObject(server.Metadata, i.server) || !slices.Contains(server.Spec.Roles, client.AgentRoleWorkload) ||
		server.Status == nil || server.Status.Phase != client.CommonPhaseReady || !i.capable(server.Status.Capabilities) ||
		server.Status.Architecture != nil && *server.Status.Architecture != obs.Engine.Architecture {
		return invalidTarget()
	}
	refs.server = server.Metadata.Generation
	return i.checkGroup(ctx, l, refs)
}

func (l workloadLookup) templateObject(m client.OrganizationMetadata, id client.UID) bool {
	return m.Org == l.ids[0] && m.Uid == id && m.Generation > 0
}

func readyForTemplate(phase client.CommonPhase) bool {
	// Fleet inventories use Unknown for active records without a live
	// connection status. The selected server itself must be Ready.
	return phase == client.CommonPhaseUnknown || phase == client.CommonPhaseReady
}

// An absent capability is covered by the signed node report. An explicit
// negative observation from any of the three live objects wins.
func (i templateInstall) capable(caps *map[string]client.Capability) bool {
	if caps == nil {
		return true
	}
	for _, name := range i.item.Requires.Capabilities {
		if c, ok := (*caps)[name]; ok && !c.Supported {
			return false
		}
	}
	return true
}

func (i templateInstall) checkGroup(ctx context.Context, l workloadLookup, refs *templateReferences) error {
	group, err := readTemplateOrg[client.PlacementGroup](ctx, l, "getPlacementGroup", i.group)
	if err != nil {
		return err
	}
	if group.Kind != "PlacementGroup" || !l.templateObject(group.Metadata, i.group) || group.Spec.Runtime != "docker" ||
		!slices.Contains(group.Spec.TargetRefs, client.TargetRef{Kind: "Server", Uid: i.server}) ||
		group.Status == nil || !readyForTemplate(group.Status.Phase) || !i.capable(group.Status.Capabilities) {
		return invalidOption("group-id")
	}
	refs.group = group.Metadata.Generation
	return nil
}

func (i templateInstall) checkInputs(ctx context.Context, l workloadLookup, refs *templateReferences) error {
	if nonzeroID(i.claim) {
		claim, err := l.volume(ctx, i.claim)
		if err != nil {
			return err
		}
		if claim.Spec.ServerRef != i.server || validate.VolumeBytes(claim.Spec.Size) < i.item.Requires.MinResources.VolumeBytes ||
			claim.Status == nil || !readyForTemplate(claim.Status.Phase) {
			return issue(errcode.CLI001, "template.claim", "--volume-claim-id")
		}
		refs.claim = claim.Metadata.Generation
	}
	for _, binding := range []struct {
		id      client.UID
		flag    string
		version *client.UID
	}{
		{i.password, "--password-secret-id", &refs.password},
		{i.databaseURL, "--database-url-secret-id", &refs.databaseURL},
		{i.appSecret, "--app-secret-id", &refs.appSecret},
	} {
		if nonzeroID(binding.id) {
			id, err := l.templateSecret(ctx, binding.id, binding.flag)
			if err != nil {
				return err
			}
			*binding.version = id
		}
	}
	if nonzeroID(refs.appSecret) && refs.databaseURL == refs.appSecret {
		return issue(errcode.CLI001, "template.secret", "--app-secret-id")
	}
	return nil
}

func (l workloadLookup) templateSecret(ctx context.Context, id client.UID, flag string) (client.UID, error) {
	res, err := callRead(ctx, l.api, "getSecret", []client.UID{l.ids[0], id}, client.GetSecretParams{AcceptLanguage: &l.lang})
	if err != nil {
		return client.UID{}, executionError(err)
	}
	secret, err := inspectSecret(res, l.guard, l.ids[0], id)
	if err != nil {
		return client.UID{}, err
	}
	m, v := secret.Metadata, secret.Status
	if m.Project == nil || *m.Project != l.ids[1] || m.Environment == nil || *m.Environment != l.ids[2] ||
		v.PlatformGenerated == nil || v.Purpose != "runtime" || !secret.usable("runtime") {
		return client.UID{}, issue(errcode.CLI001, "template.secret", flag)
	}
	return v.VersionRef, nil
}
