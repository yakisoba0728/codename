package cli

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

// Resolve only missing values. A pinned retry must reproduce its original
// request without reading a newer generation or choosing a new placement.
type appPlanInput struct {
	generation  int64
	application *client.UID // referenced in the body instead of the request path
	build       func(int64, *client.Application) (any, error)
}

func (s *session) appPlanOptions(cmd *cobra.Command, f *planForm, id string) string {
	gen := f.Int64("base-generation", 0, s.message("Application generation, read automatically if omitted", "앱 세대 번호, 생략하면 현재 앱에서 조회"))
	var example string
	if id != "planArtifactSubmit" {
		f.String("placement-id", "", s.message("Placement ID", "배치 ID"))
	}
	switch id {
	case "planAppDeploy", "planArtifactSubmit":
		f.String("digest", "", s.message("Immutable image digest (sha256:…)", "고정 이미지 다이제스트 (sha256:…)"))
		f.String("registry-id", "", s.message("Registry ID", "레지스트리 ID"))
		f.String("registry-name", "", s.message("Exact registry name", "정확한 레지스트리 이름"))
		f.String("source-sha", "", s.message("Full Git commit SHA", "전체 Git 커밋 SHA"))
		example = "<app-id> --digest sha256:" + strings.Repeat("a", 64)
		if id == "planAppDeploy" {
			f.String("build-pool-id", "", s.message("Approved Git build pool ID", "승인된 Git 빌드 풀 ID"))
			f.String("revision-id", "", s.message("Existing revision ID", "기존 리비전 ID"))
		} else {
			example += " --registry-id <registry-id> --base-generation 1"
		}
	case "planAppRestart":
		f.String("service", "", s.message("Service name", "서비스 이름"))
		f.String("placement-ref", "", s.message("Alias for --placement-id", "--placement-id의 별칭"))
		f.Bool("all", false, s.message("Restart the entire application", "앱 전체 재시작"))
		example = "<app-id> --service web"
	case "planAppScale":
		f.Int("replicas", 0, s.message("Desired replica count (1–100)", "목표 복제 수 (1~100)"))
		example = "<app-id> --replicas 2"
	case "planReleaseRollback":
		f.Bool("previous", false, s.message("Recover the last healthy revision, preferring an older success when already active", "마지막 정상 리비전으로 복구, 이미 활성 상태면 이전 성공 리비전을 우선 사용"))
		f.String("revision-id", "", s.message("Specific rollback revision ID", "복귀할 리비전 ID"))
		example = "<app-id> --previous"
	}
	f.read = func(input *request) error {
		if f.Changed("base-generation") && *gen < 1 {
			return invalidOption("base-generation")
		}
		if cmd.Flags().Changed("idempotency-key") && *gen == 0 {
			return issue(errcode.CLI001, "required", "--base-generation")
		}
		plan, err := f.applicationInput(input, id, *gen)
		if err != nil {
			return err
		}
		input.appPlan = plan
		return nil
	}
	return example
}

// An organization-scoped binding addresses the secret in the path. Resolve
// its application separately, using the selected project and environment.
func (input request) lookupIDs(link Connection) ([]client.UID, error) {
	if input.appPlan == nil || input.appPlan.application == nil {
		return input.ids, nil
	}
	project, err := requiredID(link.Project, "--project-id")
	if err != nil {
		return nil, err
	}
	env, err := requiredID(link.Environment, "--environment-id")
	if err != nil {
		return nil, err
	}
	return []client.UID{input.ids[0], project, env, *input.appPlan.application}, nil
}

func (s *session) resolveAppPlan(ctx context.Context, api client.ClientInterface, link Connection, input request, guard protector) ([]byte, error) {
	form := input.appPlan
	generation := form.generation
	var app *client.Application
	if generation == 0 {
		ids, err := input.lookupIDs(link)
		if err != nil {
			return nil, err
		}
		if len(ids) != 4 {
			return nil, issue(errcode.CLI001, "arguments", "")
		}
		response, err := api.GetApp(ctx, ids[0], ids[1], ids[2], ids[3], &client.GetAppParams{AcceptLanguage: &s.language})
		if err != nil {
			return nil, executionError(err)
		}
		data, err := readJSON(reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
		if err != nil {
			return nil, err
		}
		defer clear(data)
		app = &client.Application{}
		if json.Unmarshal(data, app) != nil || app.Kind != "Application" || app.Metadata.Org != ids[0] ||
			app.Metadata.Project != ids[1] || app.Metadata.Environment != ids[2] || app.Metadata.Uid != ids[3] || app.Metadata.Generation <= 0 {
			return nil, issue(errcode.PLATFORM001, "response", "")
		}
		generation = app.Metadata.Generation
	}
	body, err := form.build(generation, app)
	if err != nil {
		return nil, err
	}
	return json.Marshal(body)
}

func (f *planForm) applicationInput(input *request, id string, gen int64) (*appPlanInput, error) {
	placement, err := f.placement()
	if err != nil {
		return nil, err
	}
	switch id {
	case "planAppDeploy", "planArtifactSubmit":
		return f.sourceInput(input, id, gen, placement)
	case "planAppRestart":
		return f.restartInput(gen, placement)
	case "planAppScale", "planReleaseRollback":
		return f.placementInput(id, gen, placement)
	default:
		return nil, issue(errcode.CLI001, "arguments", "")
	}
}

func (f *planForm) placement() (*client.UID, error) {
	if !f.Changed("placement-ref") {
		return f.optionalUID("placement-id")
	}
	if f.Changed("placement-id") {
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	return f.optionalUID("placement-ref")
}

func (f *planForm) restartInput(gen int64, placement *client.UID) (*appPlanInput, error) {
	plan := &appPlanInput{generation: gen}
	all, _ := f.GetBool("all")
	var service *string
	if f.Changed("service") {
		value, err := f.name("service")
		if err != nil {
			return nil, err
		}
		service = &value
	}
	if all == (service != nil || placement != nil) {
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	plan.build = func(g int64, _ *client.Application) (any, error) {
		return client.RestartPlan{BaseGeneration: g, PlacementRef: placement, Service: service}, nil
	}
	return plan, nil
}

func resolvePlacement(placement *client.UID, app *client.Application) (client.UID, error) {
	target := placement
	if target == nil {
		if app == nil || app.Status == nil || app.Status.Placements == nil || len(*app.Status.Placements) != 1 {
			return client.UID{}, issue(errcode.CLI001, "required", "--placement-id")
		}
		target = &(*app.Status.Placements)[0].PlacementRef
		if *target == (client.UID{}) {
			return client.UID{}, issue(errcode.PLATFORM001, "response", "")
		}
	}
	return *target, nil
}

func (f *planForm) placementInput(id string, gen int64, placement *client.UID) (*appPlanInput, error) {
	plan := &appPlanInput{generation: gen}
	if placement == nil && gen != 0 {
		return nil, issue(errcode.CLI001, "required", "--placement-id")
	}
	revision, err := f.optionalUID("revision-id")
	if err != nil {
		return nil, err
	}
	replicas, _ := f.GetInt("replicas")
	if id == "planAppScale" {
		if !f.Changed("replicas") || replicas < 1 || replicas > 100 {
			return nil, invalidOption("replicas")
		}
	} else {
		previous, _ := f.GetBool("previous")
		if previous == (revision != nil) {
			return nil, issue(errcode.CLI001, "arguments", "")
		}
	}
	plan.build = func(g int64, app *client.Application) (any, error) {
		target, err := resolvePlacement(placement, app)
		if err != nil {
			return nil, err
		}
		if id == "planAppScale" {
			return client.ScalePlan{BaseGeneration: g, PlacementRef: target, Replicas: replicas}, nil
		}
		return client.RollbackPlan{BaseGeneration: g, PlacementRef: target, RevisionRef: revision}, nil
	}
	return plan, nil
}

var sourceCommit = regexp.MustCompile(`^[0-9a-f]{40}(?:[0-9a-f]{24})?$`)

func (f *planForm) sourceInput(input *request, id string, gen int64, placement *client.UID) (*appPlanInput, error) {
	digest, _ := f.GetString("digest")
	sha, _ := f.GetString("source-sha")
	if f.Changed("digest") {
		hex, ok := strings.CutPrefix(digest, "sha256:")
		if _, valid := nodeDigest(hex); !ok || !valid {
			return nil, invalidOption("digest")
		}
	}
	if f.Changed("source-sha") && !sourceCommit.MatchString(sha) {
		return nil, invalidOption("source-sha")
	}
	var registry *client.UID
	if f.Changed("registry-id") || f.Changed("registry-name") {
		registry = new(client.UID)
		if err := f.reference(input, "registry", registry); err != nil {
			return nil, err
		}
	}
	if id == "planArtifactSubmit" {
		return artifactInput(gen, registry, digest, sha)
	}
	return f.deployInput(gen, placement, registry, digest, sha)
}

func artifactInput(gen int64, registry *client.UID, digest, sha string) (*appPlanInput, error) {
	plan := &appPlanInput{generation: gen}
	if registry == nil {
		return nil, issue(errcode.CLI001, "required", "--registry-id")
	}
	if digest == "" {
		return nil, issue(errcode.CLI001, "required", "--digest")
	}
	plan.build = func(g int64, _ *client.Application) (any, error) {
		value := client.ArtifactPlan{BaseGeneration: g, RegistryRef: *registry, Digest: digest}
		if sha != "" {
			value.SourceSha = &sha
		}
		return value, nil
	}
	return plan, nil
}

func (f *planForm) deployInput(gen int64, placement, registry *client.UID, digest, sha string) (*appPlanInput, error) {
	plan := &appPlanInput{generation: gen}
	pool, err := f.optionalUID("build-pool-id")
	if err != nil {
		return nil, err
	}
	revision, err := f.optionalUID("revision-id")
	if err != nil {
		return nil, err
	}
	body := client.DeployPlan{}
	if placement != nil {
		body.PlacementRefs = &[]client.UID{*placement}
	}
	switch {
	case digest != "" && sha == "" && pool == nil && revision == nil:
		body.Oci = &client.ArtifactDeployInput{Digest: digest, RegistryRef: registry}
	case sha != "" && digest == "" && registry == nil && revision == nil:
		body.Git = &client.GitDeployInput{SourceSha: sha, BuildPoolRef: pool}
	case revision != nil && digest == "" && sha == "" && registry == nil && pool == nil:
		body.RevisionRef = revision
	default:
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	plan.build = func(g int64, _ *client.Application) (any, error) { body.BaseGeneration = g; return body, nil }
	return plan, nil
}
