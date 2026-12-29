package cli

import (
	"context"
	"encoding/json/v2"
	"math"
	"net/netip"
	"slices"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

func fleetOptions(cmd *cobra.Command, operation string) bool {
	flags := cmd.Flags()
	switch operation {
	case "planServerAdd":
		return flags.Changed("name") || flags.Changed("roles") || flags.Changed("private-address")
	case "planServerRemove":
		return flags.Changed("name")
	case "planAgentRevoke":
		return flags.Changed("server-id") || flags.Changed("compromised")
	}
	return false
}

// All shortcuts pass through the same plan, confirmation and MFA paths as
// reviewed JSON. Never silently ignore a supplied body or derive both sides
// of a retirement check from the management API.
func readFleetOptions(cmd *cobra.Command, op operation, input *request) error {
	flags := cmd.Flags()
	if flags.Changed("from-stdin") || flags.Changed("request-file") {
		return issue(errcode.CLI001, "arguments", "")
	}
	if !nonzeroID(input.ids[0]) {
		return issue(errcode.CLI001, "invalid", "--org-id")
	}
	if op.ID == "planServerAdd" {
		return newServerInput(cmd, op, input)
	}
	review := &retirementReview{org: input.ids[0], id: input.ids[1]}
	if !nonzeroID(review.id) {
		return issue(errcode.CLI001, "invalid", "--server-id / --agent-id")
	}
	if op.ID == "planAgentRevoke" {
		value, _ := flags.GetString("server-id")
		server, err := requiredID(value, "--server-id")
		if err != nil || !nonzeroID(server) {
			return issue(errcode.CLI001, "invalid", "--server-id")
		}
		review.server, review.name, review.kind = server, review.id.String(), client.SubjectRefKindAgent
		review.compromised, _ = flags.GetBool("compromised")
	} else {
		review.kind = client.SubjectRefKindServer
		review.name, _ = flags.GetString("name")
		if !reviewedName.MatchString(review.name) {
			return issue(errcode.CLI001, "invalid", "--name")
		}
	}
	input.retirement = review
	return nil
}

func newServerInput(cmd *cobra.Command, op operation, input *request) error {
	flags := cmd.Flags()
	name, _ := flags.GetString("name")
	if !reviewedName.MatchString(name) {
		return issue(errcode.CLI001, "invalid", "--name")
	}
	spec := client.ServerSpec{Network: client.PrivateNetwork{Provider: client.PrivateNetworkProviderByo}}
	roles, _ := flags.GetStringSlice("roles")
	if len(roles) == 0 || len(roles) > 4 {
		return issue(errcode.CLI001, "invalid", "--roles")
	}
	for _, role := range roles {
		value := client.AgentRole(role)
		if !value.Valid() || slices.Contains(spec.Roles, value) {
			return issue(errcode.CLI001, "invalid", "--roles")
		}
		spec.Roles = append(spec.Roles, value)
	}
	if flags.Changed("private-address") {
		value, _ := flags.GetString("private-address")
		ip, err := netip.ParseAddr(value)
		if err != nil || !validate.PrivateBackendIP(ip) {
			return issue(errcode.CLI001, "invalid", "--private-address")
		}
		spec.Network.PrivateAddress = new(ip.String())
	}
	if flags.Changed(networkFlag(op)) {
		// Let the existing network handler validate the requested provider
		// and arrange the optional tailnet claim.
		spec.Network.Provider = ""
	}
	var err error
	input.body, err = json.Marshal(client.ServerPlan{Name: name, Spec: spec, BaseGeneration: 0})
	if err != nil {
		return issue(errcode.CLI001, "body", "--name")
	}
	return serverNetworkInput(cmd, op, input)
}

type retirementReview struct {
	org, id, server client.UID
	name            string
	kind            client.SubjectRefKind
	generation      int
	compromised     bool
}

func retirementMismatch() error {
	return issue(errcode.RES002, "fleet.mismatch", "")
}

func (review *retirementReview) matches(meta client.OrganizationMetadata) bool {
	return meta.Org == review.org && meta.Uid == review.id && meta.Generation > 0 && meta.Generation <= math.MaxInt
}

func (review *retirementReview) body(ctx context.Context, api client.ClientInterface, language string, guard protector) ([]byte, error) {
	if review.kind == client.SubjectRefKindAgent {
		return review.revocation(ctx, api, language, guard)
	}
	response, err := api.GetServer(ctx, review.org, review.id, &client.GetServerParams{AcceptLanguage: &language})
	if err != nil {
		return nil, executionError(err)
	}
	host, err := reviewedResource[client.Server](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
	if err != nil {
		return nil, err
	}
	if !review.matches(host.Metadata) || host.Metadata.Name != review.name || host.Status == nil ||
		!host.Status.Phase.Valid() || host.Status.Phase == client.CommonPhaseDecommissioned {
		return nil, retirementMismatch()
	}
	review.generation = int(host.Metadata.Generation)
	return json.Marshal(client.BaseGeneration{BaseGeneration: review.generation})
}

func (review *retirementReview) revocation(ctx context.Context, api client.ClientInterface, language string, guard protector) ([]byte, error) {
	response, err := api.GetAgent(ctx, review.org, review.id, &client.GetAgentParams{AcceptLanguage: &language})
	if err != nil {
		return nil, executionError(err)
	}
	agent, err := reviewedResource[client.Agent](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
	if err != nil {
		return nil, err
	}
	if !review.matches(agent.Metadata) || agent.Spec.TargetRef.Kind != client.TargetRefKindServer ||
		agent.Spec.TargetRef.Uid != review.server || agent.Status == nil ||
		!agent.Status.Phase.Valid() || agent.Status.Phase == client.CommonPhaseDecommissioned {
		return nil, retirementMismatch()
	}
	review.generation = int(agent.Metadata.Generation)
	reason := "planned retirement"
	if review.compromised {
		reason = "suspected node compromise"
	}
	return json.Marshal(client.AgentRevokePlan{BaseGeneration: review.generation, Compromised: review.compromised, Reason: reason})
}

func (review *retirementReview) checkPlan(data []byte) error {
	plan, err := reviewedPlan(data, review.org.String())
	if err != nil {
		return err
	}
	if plan.Metadata.Org == nil || plan.Spec.SubjectRef.Kind != review.kind || plan.Spec.SubjectRef.Uid != review.id ||
		!plan.Status.Irreversible || plan.Status.Risk != client.RiskDestructive || plan.Status.BaseGeneration != review.generation ||
		plan.Status.SubjectName == nil || *plan.Status.SubjectName != review.name {
		return retirementMismatch()
	}
	return nil
}
