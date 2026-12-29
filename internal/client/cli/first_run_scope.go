package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
)

func (w *firstRun) ids() []client.UID {
	return []client.UID{w.org, w.project, w.environment}
}

func (w *firstRun) setScopeIDs() {
	w.summary.Organization, w.summary.Project, w.summary.Environment = w.org.String(), w.project.String(), w.environment.String()
	w.link.Organization, w.link.Project, w.link.Environment = w.summary.Organization, w.summary.Project, w.summary.Environment
}

func (w *firstRun) savedScope(ctx context.Context, allowMissing bool) error {
	for i, level := range []struct {
		kind, saved string
		id          *client.UID
	}{{"org", w.saved.Organization, &w.org}, {"project", w.saved.Project, &w.project}, {"environment", w.saved.Environment, &w.environment}} {
		if level.saved == "" && allowMissing {
			return nil
		}
		id, err := requiredID(level.saved, "--"+level.kind)
		if err != nil {
			return issue(errcode.CLI001, "first.scope", "")
		}
		*level.id = id
		ref := namedReference{kind: level.kind, target: level.id}
		if err := ref.resolve(ctx, w.api, w.ids()[:i], w.language, w.guard); err != nil {
			return err
		}
	}
	w.setScopeIDs()
	return nil
}

func (w *firstRun) prepare(ctx context.Context, in firstRunOptions) error {
	if w.SaveScope == nil {
		return issue(errcode.CLI001, "scope.session", "")
	}
	for i, item := range []struct {
		kind, name, saved, action string
		id                        *client.UID
		body                      any
	}{
		{"org", in.org, w.saved.Organization, "", &w.org, nil},
		{"project", in.project, w.saved.Project, "planProjectCreate", &w.project, client.NamedPlan{Name: in.project}},
		{"environment", in.env, w.saved.Environment, "planEnvironmentCreate", &w.environment, client.EnvironmentPlan{Name: in.env}},
	} {
		ref := namedReference{kind: item.kind, name: item.name, target: item.id}
		if err := w.ensureLevel(ctx, ref, w.ids()[:i], item.saved, item.action, item.body); err != nil {
			return err
		}
	}
	w.setScopeIDs()
	next := w.saved
	next.Organization, next.Project, next.Environment = w.summary.Organization, w.summary.Project, w.summary.Environment
	if w.saved != next {
		prompt := fmt.Sprintf(w.message("Save the verified scope %s / %s / %s in context %s?",
			"확인한 범위 %s / %s / %s을(를) 컨텍스트 %s에 저장할까요?"), in.org, in.project, in.env, cell(w.saved.Name))
		if err := w.confirm(ctx, prompt); err != nil {
			return err
		}
		if err := w.SaveScope(ctx, w.saved, next); err != nil {
			return issue(errcode.CLI001, "context", "")
		}
	}
	if in.image != "" {
		if _, err := w.ensureRegistry(ctx, in); err != nil {
			return err
		}
	}
	return w.status(ctx, in)
}

// Missing means a successful, complete, unambiguous list with no match.
// A permission error, bad page or unavailable endpoint never triggers creation.
func (w *firstRun) ensureLevel(ctx context.Context, ref namedReference, parents []client.UID, saved, action string, body any) error {
	resolve := func() error { return ref.resolve(ctx, w.api, parents, w.language, w.guard) }
	err := resolve()
	var problem *failure
	if errors.As(err, &problem) && problem.text == "ref.missing" && action != "" && saved == "" {
		if err := w.plan(ctx, action, parents, body); err != nil {
			return err
		}
		err = resolve()
	}
	if err != nil {
		return err
	}
	if disagrees(saved, ref.target.String()) {
		return issue(errcode.CLI001, "first.scope", "")
	}
	return nil
}

func (w *firstRun) registry(ctx context.Context, in firstRunOptions) (client.RegistrySummary, error) {
	var found client.RegistrySummary
	want, _ := validate.RegistryImage(in.image)
	err := scanNamedPages(w.guard, func(token *string) (reply, error) {
		ref := namedReference{kind: "registry"}
		return ref.list(ctx, w.api, []client.UID{w.org}, token, w.language)
	}, func(item client.RegistrySummary) error {
		if !nonzeroID(item.Uid) || !resourceName.MatchString(item.Name) {
			return issue(errcode.PLATFORM001, "response", "")
		}
		matches := want.Origin == item.Origin && want.Repository == item.Repository
		if item.Name != in.registry {
			if in.image != "" && matches {
				return issue(errcode.RES002, "first.registry", "--registry-name")
			}
			return nil
		}
		if nonzeroID(found.Uid) || in.image != "" && !matches {
			return issue(errcode.RES002, "first.registry", "--registry-name")
		}
		image := strings.TrimPrefix(item.Origin, "https://") + "/" + item.Repository
		parsed, err := validate.RegistryImage(image)
		if err != nil || parsed.Origin != item.Origin || parsed.Repository != item.Repository ||
			item.Generation == nil || *item.Generation < 1 {
			return issue(errcode.PLATFORM001, "response", "")
		}
		found = item
		w.summary.Registry, w.summary.RegistryGeneration, w.summary.ImageRepository = item.Uid.String(), *item.Generation, image
		return nil
	})
	return found, err
}

func (w *firstRun) ensureRegistry(ctx context.Context, in firstRunOptions) (client.RegistrySummary, error) {
	registry, err := w.registry(ctx, in)
	if err != nil || nonzeroID(registry.Uid) {
		return registry, err
	}
	ref, err := validate.RegistryImage(in.image)
	if err != nil {
		return registry, issue(errcode.CLI001, "first.image", "--image")
	}
	plan := client.RegistryPlan{Name: in.registry, Origin: ref.Origin, Repository: ref.Repository}
	if err := w.plan(ctx, "planRegistrySet", []client.UID{w.org}, plan); err != nil {
		return registry, err
	}
	registry, err = w.registry(ctx, in)
	if err == nil && !nonzeroID(registry.Uid) {
		return registry, issue(errcode.RES001, "first.registry", "--registry-name")
	}
	return registry, err
}
