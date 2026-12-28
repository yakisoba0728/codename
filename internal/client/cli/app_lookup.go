package cli

import (
	"context"
	"encoding/json"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

// Only resolve names inside the selected environment. Reject partial
// traversal and duplicate matches before constructing any change plan.
func (s *session) findApp(ctx context.Context, api client.ClientInterface, link Connection, ids []client.UID, name string, guard protector) (client.UID, error) {
	var found client.UID
	if link.Accept != jsonType {
		link.Accept = jsonType
		var err error
		api, err = s.NewClient(ctx, link)
		if err != nil || api == nil {
			return client.UID{}, cliConnectionError(err)
		}
	}
	params := &client.ListAppParams{PageSize: new(100), AcceptLanguage: &s.language}
	seen := map[string]bool{}
	for {
		response, err := api.ListApp(ctx, ids[0], ids[1], ids[2], params)
		if err != nil {
			return client.UID{}, executionError(err)
		}
		data, err := readJSON(reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
		if err != nil {
			return client.UID{}, err
		}
		var page client.ApplicationPage
		err = json.Unmarshal(data, &page)
		clear(data)
		if err != nil || page.Items == nil {
			return client.UID{}, issue(errcode.PLATFORM001, "response", "")
		}
		for _, app := range page.Items {
			meta := app.Metadata
			if app.Kind != "Application" || meta.Org != ids[0] || meta.Project != ids[1] || meta.Environment != ids[2] || !nonzeroID(meta.Uid) {
				return client.UID{}, issue(errcode.PLATFORM001, "response", "")
			}
			if meta.Name != name {
				continue
			}
			if nonzeroID(found) {
				return client.UID{}, issue(errcode.CLI001, "app.name-ambiguous", "--app-id")
			}
			found = meta.Uid
		}
		if page.NextPageToken == nil {
			break
		}
		token := *page.NextPageToken
		if !validCursor(token) || seen[token] {
			return client.UID{}, issue(errcode.PLATFORM001, "response", "")
		}
		seen[token] = true
		params.PageToken = &token
	}
	if !nonzeroID(found) {
		return client.UID{}, issue(errcode.RES001, "app.name-missing", "")
	}
	return found, nil
}
