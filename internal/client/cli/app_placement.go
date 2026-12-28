package cli

import (
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

// The request body and the resolver share ids. Allocate it once so a named
// selection keeps the caller's order even if app status lists it differently.
type appPlacements struct {
	ids   []client.UID
	names []string
}

func (p appPlacements) single() *client.UID {
	if len(p.ids) == 0 {
		return nil
	}
	return &p.ids[0]
}

func (f *planForm) appPlacements(multiple bool) (appPlacements, error) {
	field := ""
	for _, name := range []string{"placement-id", "placement-name", "placement-ref"} {
		if !f.Changed(name) {
			continue
		}
		if field != "" {
			return appPlacements{}, issue(errcode.CLI001, "ref.choice", "--"+field+" / --"+name)
		}
		field = name
	}
	if field == "" {
		return appPlacements{}, nil
	}
	raw, _ := f.GetStringArray(field)
	values := strings.Split(strings.Join(raw, ","), ",")
	if len(values) > 100 || !multiple && len(values) != 1 {
		return appPlacements{}, invalidOption(field)
	}
	p := appPlacements{ids: make([]client.UID, len(values))}
	seen := make(map[string]bool, len(values))
	for i, value := range values {
		if seen[value] {
			return appPlacements{}, invalidOption(field)
		}
		seen[value] = true
		if field == "placement-name" {
			if !resourceName.MatchString(value) {
				return appPlacements{}, invalidOption(field)
			}
			p.names = values
			continue
		}
		id, err := requiredID(value, "--"+field)
		if err != nil || !nonzeroID(id) {
			return appPlacements{}, invalidOption(field)
		}
		p.ids[i] = id
	}
	return p, nil
}

// Only the selected application's server-assigned placement IDs may be used.
// A declaration may be visible before all placements have received an ID.
func (p appPlacements) resolve(app *client.Application) error {
	if len(p.names) == 0 {
		return nil
	}
	declared := make(map[string]bool, len(app.Spec.Placements))
	for _, item := range app.Spec.Placements {
		if declared[item.Name] {
			return issue(errcode.PLATFORM001, "response", "")
		}
		declared[item.Name] = true
	}
	byName := map[string]client.UID{}
	seen := map[client.UID]bool{}
	if app.Status != nil && app.Status.Placements != nil {
		for _, item := range *app.Status.Placements {
			if !resourceName.MatchString(item.Name) || !nonzeroID(item.PlacementRef) || seen[item.PlacementRef] ||
				nonzeroID(byName[item.Name]) || len(declared) > 0 && !declared[item.Name] {
				return issue(errcode.PLATFORM001, "response", "")
			}
			byName[item.Name], seen[item.PlacementRef] = item.PlacementRef, true
		}
	}
	for i, name := range p.names {
		id, found := byName[name]
		if !found {
			return issue(errcode.RES001, "app.placement-missing", "--placement-name")
		}
		p.ids[i] = id
	}
	return nil
}

func checkRestartService(app *client.Application, placement *client.UID, service *string) error {
	if app == nil || service == nil {
		return nil
	}
	if _, ok := app.Spec.Services[*service]; app.Spec.Services != nil && !ok {
		return invalidOption("service")
	}
	if placement == nil || app.Status == nil || app.Status.Placements == nil {
		return nil
	}
	for _, item := range *app.Status.Placements {
		if item.PlacementRef != *placement {
			continue
		}
		for _, spec := range app.Spec.Placements {
			if spec.Name == item.Name && spec.Service != *service {
				return issue(errcode.CLI001, "app.placement-service", "--service")
			}
		}
	}
	return nil
}
