package cli

import (
	"context"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

func (s *session) addScopeCommand(ctx context.Context, root *cobra.Command) {
	cmd := ensureCommand(root, "context set-scope")
	cmd.Args = noArgs
	cmd.Short = s.message("Verify and save default organization, project and environment IDs", "기본 조직·프로젝트·환경의 ID를 확인하고 저장")
	cmd.Long = s.message(
		"Choose a name or UUID per level. Saved parent IDs are verified again. Omitted children are cleared. Only the selected local context changes.",
		"단계별로 이름 또는 UUID를 선택합니다. 저장된 상위 ID는 다시 확인하고 생략한 하위 범위는 지웁니다. 선택한 로컬 컨텍스트만 바뀝니다.")
	cmd.Example = "  codename context set-scope --org-name default --project-name storefront --environment-name production"
	flags := cmd.Flags()
	flags.String("org-name", "", s.message("Exact organization name", "조직 이름과 정확히 일치"))
	flags.String("project-name", "", s.message("Exact project name", "프로젝트 이름과 정확히 일치"))
	flags.String("environment-name", "", s.message("Exact environment name", "환경 이름과 정확히 일치"))
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return s.setScope(ctx, cmd)
	}
}

type scopeSelector struct {
	kind, name, id string
}

func (sel *scopeSelector) read(cmd *cobra.Command) (bool, error) {
	flag := sel.kind + "-name"
	if !cmd.Flags().Changed(flag) {
		return cmd.Flags().Changed(sel.kind), nil
	}
	if cmd.Flags().Changed(sel.kind) {
		return false, issue(errcode.CLI001, "ref.choice", "--"+sel.kind+" / --"+flag)
	}
	sel.name, _ = cmd.Flags().GetString(flag)
	if !resourceName.MatchString(sel.name) {
		return false, invalidOption(flag)
	}
	return true, nil
}

// A saved ID can fill in a missing parent, never a child of a new selection.
func (s *session) scopeSelectors(cmd *cobra.Command, saved SavedContext) ([]scopeSelector, error) {
	levels := []scopeSelector{{kind: "org", id: s.org}, {kind: "project", id: s.project}, {kind: "environment", id: s.environment}}
	parents := []string{saved.Organization, saved.Project, saved.Environment}
	firstLevel, lastLevel := -1, -1
	for i := range levels {
		specified, err := levels[i].read(cmd)
		if err != nil {
			return nil, err
		}
		if specified {
			if firstLevel < 0 {
				firstLevel = i
			}
			lastLevel = i
		}
	}
	if lastLevel < 0 {
		return nil, usageIssue(cmd)
	}
	for i := 0; i <= lastLevel; i++ {
		if i < firstLevel {
			levels[i].id = parents[i]
		}
		if levels[i].name == "" {
			if _, err := requiredID(levels[i].id, "--"+levels[i].kind); err != nil {
				return nil, err
			}
		}
	}
	return levels[:lastLevel+1], nil
}

func (s *session) setScope(ctx context.Context, cmd *cobra.Command) error {
	saved, err := s.selected(ctx)
	if err != nil || saved.CredentialRef == "" || s.SaveScope == nil || s.Getenv("CODENAME_TOKEN") != "" {
		return issue(errcode.CLI001, "scope.session", "")
	}
	if err := s.setOutput(saved.Output); err != nil {
		return err
	}
	levels, err := s.scopeSelectors(cmd, saved)
	if err != nil {
		return err
	}
	link, err := s.connect(ctx, saved, s.scopes(saved), jsonType)
	if err != nil {
		return err
	}
	defer link.Credential.Destroy()
	guard := guardFor(link)
	if len(guard) != 1 || !strings.HasPrefix(guard[0], "cdn_session_") {
		return issue(errcode.CLI001, "scope.session", "")
	}
	if s.NewClient == nil {
		return issue(errcode.PLATFORM001, "connection", "")
	}
	api, err := s.NewClient(ctx, link)
	if err != nil || api == nil {
		return cliConnectionError(err)
	}
	next, err := s.resolveScope(ctx, api, guard, saved, levels)
	if err != nil {
		return err
	}
	if err := s.SaveScope(ctx, saved, next); err != nil {
		return issue(errcode.CLI001, "context", "")
	}
	return s.writeValue(next, guard)
}

func (s *session) resolveScope(ctx context.Context, api client.ClientInterface, guard protector, saved SavedContext, levels []scopeSelector) (SavedContext, error) {
	next := saved
	next.Organization, next.Project, next.Environment = "", "", ""
	fields := []*string{&next.Organization, &next.Project, &next.Environment}
	ids := make([]client.UID, len(levels))
	for i, sel := range levels {
		if sel.id != "" {
			ids[i], _ = requiredID(sel.id, "--"+sel.kind)
		}
		ref := namedReference{sel.kind, sel.name, &ids[i]}
		if err := ref.resolve(ctx, api, ids[:i], s.language, guard); err != nil {
			return SavedContext{}, err
		}
		*fields[i] = ids[i].String()
		if disagrees(saved.Organization, next.Organization) {
			return SavedContext{}, issue(errcode.CLI001, "scope.organization", "")
		}
	}
	for i, key := range []string{"CODENAME_ORG", "CODENAME_PROJECT", "CODENAME_ENVIRONMENT"} {
		if value := s.Getenv(key); value != "" && !strings.EqualFold(value, *fields[i]) {
			return SavedContext{}, issue(errcode.CLI001, "scope.environment", key)
		}
	}
	return next, nil
}

func (ref namedReference) listScope(ctx context.Context, api client.ClientInterface, ids []client.UID, token *string, lang string) (reply, error) {
	switch {
	case ref.kind == "org" && len(ids) == 0:
		response, err := api.ListOrg(ctx, &client.ListOrgParams{PageSize: new(100), PageToken: token, AcceptLanguage: &lang})
		if err != nil {
			return reply{}, err
		}
		return reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, nil
	case ref.kind == "project" && len(ids) == 1:
		response, err := api.ListProject(ctx, ids[0], &client.ListProjectParams{PageSize: new(100), PageToken: token, AcceptLanguage: &lang})
		if err != nil {
			return reply{}, err
		}
		return reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, nil
	case ref.kind == "environment" && len(ids) == 2:
		response, err := api.ListEnv(ctx, ids[0], ids[1], &client.ListEnvParams{PageSize: new(100), PageToken: token, AcceptLanguage: &lang})
		if err != nil {
			return reply{}, err
		}
		return reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, nil
	default:
		return reply{}, issue(errcode.CLI001, "arguments", "")
	}
}
