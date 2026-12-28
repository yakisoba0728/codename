package cli

import (
	"context"
	"encoding/json"
	"net/http"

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
	for _, ref := range input.names {
		if err := ref.resolve(ctx, api, input.ids, s.language, guard); err != nil {
			return err
		}
	}
	return nil
}

func (ref namedReference) list(ctx context.Context, api client.ClientInterface, ids []client.UID, token *string, lang string) (*http.Response, error) {
	switch ref.kind {
	case "app":
		return api.ListApp(ctx, ids[0], ids[1], ids[2], &client.ListAppParams{
			PageSize: new(100), PageToken: token, AcceptLanguage: &lang,
		})
	case "group":
		return api.ListPlacementGroup(ctx, ids[0], &client.ListPlacementGroupParams{
			PageSize: new(100), PageToken: token, AcceptLanguage: &lang,
		})
	case "registry":
		return api.ListRegistry(ctx, ids[0], &client.ListRegistryParams{
			PageSize: new(100), PageToken: token, AcceptLanguage: &lang,
		})
	default:
		return nil, issue(errcode.CLI001, "arguments", "")
	}
}

// RegistrySummary is flat. Applications and placement groups carry scope
// metadata as well, which must agree with the requested path on every page.
type namedResource struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Uid, Org, Project, Environment client.UID
		Name                           string
	} `json:"metadata"`
	Uid  client.UID `json:"uid"`
	Name string     `json:"name"`
}

func (r namedResource) identity(kind string, ids []client.UID) (string, client.UID, bool) {
	m := r.Metadata
	switch kind {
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
		data, err := readJSON(reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
		if err != nil {
			return err
		}
		var page struct {
			Items []namedResource `json:"items"`
			Next  *string         `json:"nextPageToken"`
		}
		err = json.Unmarshal(data, &page)
		clear(data)
		if err != nil || page.Items == nil {
			return issue(errcode.PLATFORM001, "response", "")
		}
		for _, item := range page.Items {
			name, id, ok := item.identity(ref.kind, ids)
			if !ok || !nonzeroID(id) || name == "" {
				return issue(errcode.PLATFORM001, "response", "")
			}
			if name != ref.name {
				continue
			}
			if nonzeroID(found) {
				return issue(errcode.CLI001, "ref.ambiguous", "--"+ref.kind+"-id")
			}
			found = id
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
		return issue(errcode.RES001, "ref.missing", "--"+ref.kind+"-name")
	}
	*ref.target = found
	return nil
}
