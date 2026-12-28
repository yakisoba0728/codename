package cli

import (
	"context"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

// Named references are resolved after local validation but before encoding
// the API request. Only immutable IDs go into the URL or plan.
type namedReference struct {
	kind, name string
	target     *client.UID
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

func (s *session) resolveNames(ctx context.Context, api client.ClientInterface, link Connection, input request, guard protector) error {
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
	for _, ref := range input.names {
		if err := ref.resolve(ctx, api, ids, s.language, guard); err != nil {
			return err
		}
	}
	return nil
}

func (ref namedReference) list(ctx context.Context, api client.ClientInterface, ids []client.UID, token *string, lang string) (reply, error) {
	switch ref.kind {
	case "org", "project", "environment":
		return ref.listScope(ctx, api, ids, token, lang)
	case "app":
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

type namedPage struct {
	Items []namedResource `json:"items"`
	Next  *string         `json:"nextPageToken"`
}

func (ref namedReference) match(items []namedResource, ids []client.UID, found client.UID) (client.UID, error) {
	for _, item := range items {
		name, id, ok := item.identity(ref.kind, ids)
		if !ok || !nonzeroID(id) || name == "" {
			return client.UID{}, issue(errcode.PLATFORM001, "response", "")
		}
		if ref.name != "" && name != ref.name || ref.name == "" && id != *ref.target {
			continue
		}
		if nonzeroID(found) {
			return client.UID{}, issue(errcode.CLI001, "ref.ambiguous", "--"+ref.kind+"-id")
		}
		found = id
	}
	return found, nil
}

// Finish scanning even after a match. A duplicate, malformed page or repeated
// cursor must never turn an ambiguous lookup into a change.
func (ref namedReference) resolve(ctx context.Context, api client.ClientInterface, ids []client.UID, lang string, guard protector) error {
	var found client.UID
	var cursor *string
	seen := map[string]bool{}
	for {
		response, err := ref.list(ctx, api, ids, cursor, lang)
		if err != nil {
			return executionError(err)
		}
		page, err := reviewedResource[namedPage](response, guard)
		if err != nil {
			return err
		}
		if page.Items == nil {
			return issue(errcode.PLATFORM001, "response", "")
		}
		found, err = ref.match(page.Items, ids, found)
		if err != nil {
			return err
		}
		if page.Next == nil {
			break
		}
		if *page.Next == "" || !validCursor(*page.Next) || seen[*page.Next] {
			return issue(errcode.PLATFORM001, "response", "")
		}
		seen[*page.Next] = true
		cursor = page.Next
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
