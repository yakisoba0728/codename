package cli

import (
	"context"
	"slices"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

// A Docker server may have both roles. Resolve all selectors in one unfiltered
// traversal so a role filter cannot hide an ambiguous name on another page.
func resolvePlacementServers(ctx context.Context, api client.ClientInterface, org client.UID, refs []namedReference, lang string, guard protector) error {
	wanted := make(map[string][]namedReference, len(refs))
	for _, ref := range refs {
		wanted[ref.name] = append(wanted[ref.name], ref)
	}
	err := scanNamedPages(guard, func(token *string) (reply, error) {
		response, err := api.ListServer(ctx, org, &client.ListServerParams{
			PageSize: new(100), PageToken: token, AcceptLanguage: &lang,
		})
		if err != nil {
			return reply{}, err
		}
		return reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, nil
	}, func(server client.Server) error {
		return matchPlacementServer(org, server, wanted[server.Metadata.Name])
	})
	if err != nil {
		return err
	}
	// Distinct names must never silently collapse to one member.
	byID := make(map[client.UID]string, len(refs))
	for _, ref := range refs {
		id := *ref.target
		if !nonzeroID(id) {
			return issue(errcode.RES001, "ref.missing", "--"+ref.kind+"-name")
		}
		if name, ok := byID[id]; ok && name != ref.name {
			return issue(errcode.PLATFORM001, "response", "")
		}
		byID[id] = ref.name
	}
	return nil
}

func matchPlacementServer(org client.UID, server client.Server, refs []namedReference) error {
	m, roles := server.Metadata, server.Spec.Roles
	if server.Kind != client.ServerKindServer || m.Org != org || !nonzeroID(m.Uid) || !resourceName.MatchString(m.Name) ||
		len(roles) == 0 || len(roles) > 4 {
		return issue(errcode.PLATFORM001, "response", "")
	}
	for i, role := range roles {
		if !role.Valid() || slices.Contains(roles[:i], role) {
			return issue(errcode.PLATFORM001, "response", "")
		}
	}
	for _, ref := range refs {
		if nonzeroID(*ref.target) {
			return issue(errcode.CLI001, "ref.ambiguous", "--"+ref.kind+"-id")
		}
		role := client.AgentRoleWorkload
		if ref.kind == "edge-server" {
			role = client.AgentRoleEdge
		}
		if !slices.Contains(roles, role) || server.Status != nil && server.Status.Phase == client.CommonPhaseDecommissioned {
			return invalidOption(ref.kind + "-name")
		}
		*ref.target = m.Uid
	}
	return nil
}
