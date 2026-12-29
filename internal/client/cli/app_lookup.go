package cli

import (
	"context"
	"encoding/json"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

// Named references are resolved after local validation but before encoding
// the API request. Only immutable IDs go into the URL or plan.
type namedReference struct {
	kind, name string
	target     *client.UID
}

// Events and operations carry their scope in query parameters. Other lists
// already have these IDs in the path. Resolve the name in that exact scope
// and encode applicationRef only once the full lookup has succeeded.
func (input *request) filterByAppName(cmd *cobra.Command, scopes map[string]string, params map[string]any) error {
	if cmd.Flags().Changed("application-ref") {
		return issue(errcode.CLI001, "ref.choice", "--app-name / --application-ref")
	}
	name, _ := cmd.Flags().GetString("app-name")
	if !resourceName.MatchString(name) {
		return invalidOption("app-name")
	}
	if len(input.ids) == 0 {
		for _, field := range []string{"org-id", "project-id", "environment-id"} {
			id, err := requiredID(scopes[field], "--"+field)
			if err != nil {
				return err
			}
			input.ids = append(input.ids, id)
		}
	}
	id := new(client.UID)
	input.names = append(input.names, namedReference{"app", name, id})
	params["applicationRef"] = id
	input.namedQuery = params
	return nil
}

func (f *planForm) reference(input *request, kind string, target *client.UID) error {
	idFlag, nameFlag := kind+"-id", kind+"-name"
	if f.Changed(idFlag) == f.Changed(nameFlag) {
		return issue(errcode.CLI001, "ref.choice", "--"+idFlag+" / --"+nameFlag)
	}
	if f.Changed(nameFlag) {
		name, err := f.name(nameFlag)
		if err != nil {
			return err
		}
		input.names = append(input.names, namedReference{kind, name, target})
		return nil
	}
	id, err := f.uid(idFlag)
	*target = id
	return err
}

func (s *session) resolveNames(ctx context.Context, api client.ClientInterface, link Connection, input *request, guard protector) error {
	if link.Accept != jsonType {
		link.Accept = jsonType
		var err error
		api, err = s.NewClient(ctx, link)
		if err != nil || api == nil {
			return cliConnectionError(err)
		}
	}
	ids, err := input.lookupIDs(link)
	if err != nil {
		return err
	}
	var servers []namedReference
	for _, ref := range input.names {
		if ref.kind == "server" || ref.kind == "edge-server" {
			servers = append(servers, ref)
			continue
		}
		if err := ref.resolve(ctx, api, ids, s.language, guard); err != nil {
			return err
		}
	}
	if len(servers) > 0 {
		return resolvePlacementServers(ctx, api, ids[0], servers, s.language, guard)
	}
	if input.namedQuery != nil {
		input.params, err = json.Marshal(input.namedQuery)
		return err
	}
	return nil
}

func (ref namedReference) list(ctx context.Context, api client.ClientInterface, ids []client.UID, token *string, lang string) (reply, error) {
	switch ref.kind {
	case "org", "project", "environment":
		return ref.listScope(ctx, api, ids, token, lang)
	case "app":
		if len(ids) < 3 {
			return reply{}, issue(errcode.CLI001, "arguments", "")
		}
		response, err := api.ListApp(ctx, ids[0], ids[1], ids[2], &client.ListAppParams{
			PageSize: new(100), PageToken: token, AcceptLanguage: &lang,
		})
		if err != nil {
			return reply{}, err
		}
		return reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, nil
	case "group":
		response, err := api.ListPlacementGroup(ctx, ids[0], &client.ListPlacementGroupParams{
			PageSize: new(100), PageToken: token, AcceptLanguage: &lang,
		})
		if err != nil {
			return reply{}, err
		}
		return reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, nil
	case "registry":
		response, err := api.ListRegistry(ctx, ids[0], &client.ListRegistryParams{
			PageSize: new(100), PageToken: token, AcceptLanguage: &lang,
		})
		if err != nil {
			return reply{}, err
		}
		return reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, nil
	default:
		return reply{}, issue(errcode.CLI001, "arguments", "")
	}
}

// RegistrySummary is flat. Applications and placement groups carry scope
// metadata as well, which must agree with the requested path on every page.
type namedResource struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Uid         client.UID `json:"uid"`
		Org         client.UID `json:"org"`
		Project     client.UID `json:"project"`
		Environment client.UID `json:"environment"`
		Name        string     `json:"name"`
	} `json:"metadata"`
	Uid  client.UID `json:"uid"`
	Name string     `json:"name"`
}

func (r namedResource) identity(kind string, ids []client.UID) (string, client.UID, bool) {
	m := r.Metadata
	switch kind {
	case "org":
		return m.Name, m.Uid, r.Kind == "Organization"
	case "project":
		return m.Name, m.Uid, r.Kind == "Project" && m.Org == ids[0]
	case "environment":
		return m.Name, m.Uid, r.Kind == "Environment" && m.Org == ids[0] && m.Project == ids[1]
	case "app":
		return m.Name, m.Uid, r.Kind == "Application" && m.Org == ids[0] && m.Project == ids[1] && m.Environment == ids[2]
	case "group":
		return m.Name, m.Uid, r.Kind == "PlacementGroup" && m.Org == ids[0]
	case "registry":
		return r.Name, r.Uid, r.Kind == ""
	default:
		return "", client.UID{}, false
	}
}

type namedPage[T any] struct {
	Items []T     `json:"items"`
	Next  *string `json:"nextPageToken"`
}

// Finish scanning even after a match. A duplicate, malformed page or repeated
// cursor must never turn an ambiguous lookup into a change.
func scanNamedPages[T any](guard protector, list func(*string) (reply, error), visit func(T) error) error {
	var cursor *string
	seen := map[string]bool{}
	for {
		response, err := list(cursor)
		if err != nil {
			return executionError(err)
		}
		page, err := reviewedResource[namedPage[T]](response, guard)
		if err != nil {
			return err
		}
		if page.Items == nil || len(page.Items) > 100 {
			return issue(errcode.PLATFORM001, "response", "")
		}
		for _, item := range page.Items {
			if err := visit(item); err != nil {
				return err
			}
		}
		if page.Next == nil {
			return nil
		}
		if !validCursor(*page.Next) || seen[*page.Next] {
			return issue(errcode.PLATFORM001, "response", "")
		}
		seen[*page.Next] = true
		cursor = page.Next
	}
}

func (ref namedReference) resolve(ctx context.Context, api client.ClientInterface, ids []client.UID, lang string, guard protector) error {
	var found client.UID
	err := scanNamedPages(guard, func(token *string) (reply, error) {
		return ref.list(ctx, api, ids, token, lang)
	}, func(item namedResource) error {
		name, id, ok := item.identity(ref.kind, ids)
		if !ok || !nonzeroID(id) || name == "" {
			return issue(errcode.PLATFORM001, "response", "")
		}
		if ref.name != "" && name != ref.name || ref.name == "" && id != *ref.target {
			return nil
		}
		if nonzeroID(found) {
			return issue(errcode.CLI001, "ref.ambiguous", "--"+ref.kind+"-id")
		}
		found = id
		return nil
	})
	if err != nil {
		return err
	}
	if !nonzeroID(found) {
		if ref.name == "" {
			return issue(errcode.RES001, "scope.unknown", "--"+ref.kind)
		}
		return issue(errcode.RES001, "ref.missing", "--"+ref.kind+"-name")
	}
	*ref.target = found
	return nil
}
