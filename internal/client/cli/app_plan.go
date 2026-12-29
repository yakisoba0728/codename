package cli

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/codename-dev/codename/internal/client/rest"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

// Resolve only missing values. A pinned retry must reproduce its original
// request without reading a newer generation or choosing a new placement.
type appPlanInput struct {
	generation  int64
	inspect     bool        // derived plans must also validate the stored workload profile
	application *client.UID // referenced in the body instead of the request path
	placements  appPlacements
	build       func(int64, *client.Application) (any, error)
}

func (s *session) appPlanOptions(cmd *cobra.Command, f *planForm, id string) string {
	gen := f.Int64("base-generation", 0, s.message("Application generation, read automatically if omitted", "앱 세대 번호, 생략하면 현재 앱에서 조회"))
	var example string
	if id != "planArtifactSubmit" {
		repeat := ""
		if id == "planAppDeploy" {
			repeat = s.message(" (repeat for multiple placements)", " (여러 배치는 반복 지정)")
		}
		f.StringArray("placement-id", nil, s.message("Placement ID", "배치 ID")+repeat)
		f.StringArray("placement-name", nil, s.message("Exact placement name from app status", "app status에 표시된 배치 이름")+repeat)
	}
	switch id {
	case "planAppDeploy", "planArtifactSubmit":
		f.Var(new(singleSelector), "digest", s.message("Immutable image digest (sha256:…)", "고정 이미지 다이제스트 (sha256:…)"))
		f.Var(new(singleSelector), "registry-id", s.message("Registry ID", "레지스트리 ID"))
		f.Var(new(singleSelector), "registry-name", s.message("Exact registry name", "정확한 레지스트리 이름"))
		f.Var(new(singleSelector), "source-sha", s.message("Full Git commit SHA", "전체 Git 커밋 SHA"))
		example = "<app-id> --digest sha256:" + strings.Repeat("a", 64)
		if id == "planAppDeploy" {
			f.Var(new(singleSelector), "build-pool-id", s.message("Approved Git build pool ID", "승인된 Git 빌드 풀 ID"))
			f.Var(new(singleSelector), "revision-id", s.message("Existing revision ID", "기존 리비전 ID"))
		} else {
			example += " --registry-id <registry-id> --base-generation 1"
		}
	case "planAppRestart":
		f.Var(new(singleSelector), "service", s.message("Service name", "서비스 이름"))
		f.StringArray("placement-ref", nil, s.message("Alias for --placement-id", "--placement-id의 별칭"))
		f.Bool("all", false, s.message("Restart the entire application", "앱 전체 재시작"))
		example = "<app-id> --service web"
	case "planAppScale":
		f.Int("replicas", 0, s.message(
			"Desired count (0–100). Zero stops an eligible unrouted Docker app and discards container writes. A positive count resumes its last healthy revision.",
			"목표 복제 수(0~100). 0은 경로 없는 지원 대상 Docker 앱을 중지하고 컨테이너의 변경을 버립니다. 양수로 마지막 정상 리비전을 재개합니다."))
		example = "<app-id> --replicas 2"
	case "planReleaseRollback":
		f.Bool("previous", false, s.message("Recover the last healthy revision, preferring an older success when already active", "마지막 정상 리비전으로 복구, 이미 활성 상태면 이전 성공 리비전을 우선 사용"))
		f.Var(new(singleSelector), "revision-id", s.message("Specific rollback revision ID", "복귀할 리비전 ID"))
		example = "<app-id> --previous"
	}
	f.read = func(input *request) error {
		if f.Changed("base-generation") && *gen < 1 {
			return invalidOption("base-generation")
		}
		if cmd.Flags().Changed("idempotency-key") && *gen == 0 {
			return issue(errcode.CLI001, "required", "--base-generation")
		}
		if cmd.Flags().Changed("idempotency-key") && f.Changed("placement-name") {
			return issue(errcode.CLI001, "ref.retry", "--placement-id")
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
	if form.inspect || generation == 0 || len(form.placements.names) != 0 {
		ids, err := input.lookupIDs(link)
		if err != nil {
			return nil, err
		}
		if len(ids) != 4 {
			return nil, issue(errcode.CLI001, "arguments", "")
		}
		response, err := rest.TakeResponse(api.GetApp(ctx, ids[0], ids[1], ids[2], ids[3], &client.GetAppParams{AcceptLanguage: &s.language}))
		if err != nil {
			return nil, executionError(err)
		}
		data, err := readJSON(replyFrom(response), guard)
		if err != nil {
			return nil, err
		}
		defer clear(data)
		app = &client.Application{}
		if json.Unmarshal(data, app) != nil || app.Kind != "Application" || app.Metadata.Org != ids[0] ||
			app.Metadata.Project != ids[1] || app.Metadata.Environment != ids[2] || app.Metadata.Uid != ids[3] || app.Metadata.Generation <= 0 {
			return nil, issue(errcode.PLATFORM001, "response", "")
		}
		if generation != 0 && generation != app.Metadata.Generation {
			return nil, issue(errcode.PLAN003, "", "--base-generation")
		}
		generation = app.Metadata.Generation
		if err := form.placements.resolve(app); err != nil {
			return nil, err
		}
	}
	body, err := form.build(generation, app)
	if err != nil {
		return nil, err
	}
	return json.Marshal(body)
}

func (f *planForm) applicationInput(input *request, id string, gen int64) (*appPlanInput, error) {
	placements, err := f.appPlacements(id == "planAppDeploy")
	if err != nil {
		return nil, err
	}
	var plan *appPlanInput
	switch id {
	case "planAppDeploy", "planArtifactSubmit":
		plan, err = f.sourceInput(input, id, gen, placements.ids)
	case "planAppRestart":
		plan, err = f.restartInput(gen, placements.single())
	case "planAppScale", "planReleaseRollback":
		plan, err = f.placementInput(id, gen, placements.single())
	default:
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	if err != nil {
		return nil, err
	}
	plan.placements = placements
	return plan, nil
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
		return nil, issue(errcode.CLI001, "app.restart-target", "")
	}
	plan.build = func(g int64, app *client.Application) (any, error) {
		if err := checkRestartService(app, placement, service); err != nil {
			return nil, err
		}
		return client.RestartPlan{BaseGeneration: g, PlacementRef: placement, Service: service}, nil
	}
	return plan, nil
}

func resolvePlacement(placement *client.UID, app *client.Application) (client.UID, error) {
	target := placement
	if target == nil {
		if app == nil || app.Status == nil || app.Status.Placements == nil || len(*app.Status.Placements) != 1 || len(app.Spec.Placements) > 1 {
			return client.UID{}, issue(errcode.CLI001, "app.placement-required", "")
		}
		row := (*app.Status.Placements)[0]
		target = &row.PlacementRef
		if !nonzeroID(*target) || len(app.Spec.Placements) == 1 && row.Name != app.Spec.Placements[0].Name {
			return client.UID{}, issue(errcode.PLATFORM001, "response", "")
		}
	}
	return *target, nil
}

func (f *planForm) placementInput(id string, gen int64, placement *client.UID) (*appPlanInput, error) {
	plan := &appPlanInput{generation: gen}
	if placement == nil && gen != 0 {
		return nil, issue(errcode.CLI001, "app.placement-required", "")
	}
	revision, err := f.optionalUID("revision-id")
	if err != nil {
		return nil, err
	}
	replicas, _ := f.GetInt("replicas")
	if id == "planAppScale" {
		if !f.Changed("replicas") || replicas < 0 || replicas > 100 {
			return nil, invalidOption("replicas")
		}
	} else {
		previous, _ := f.GetBool("previous")
		if previous == (revision != nil) {
			return nil, issue(errcode.CLI001, "app.rollback-source", "")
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

func (f *planForm) sourceInput(input *request, id string, gen int64, placements []client.UID) (*appPlanInput, error) {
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
	return f.deployInput(gen, placements, registry, digest, sha)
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

func (f *planForm) deployInput(gen int64, placements []client.UID, registry *client.UID, digest, sha string) (*appPlanInput, error) {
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
	if len(placements) > 0 {
		body.PlacementRefs = &placements
	}
	switch {
	case digest != "" && sha == "" && pool == nil && revision == nil:
		body.Oci = &client.ArtifactDeployInput{Digest: digest, RegistryRef: registry}
	case sha != "" && digest == "" && registry == nil && revision == nil:
		body.Git = &client.GitDeployInput{SourceSha: sha, BuildPoolRef: pool}
	case revision != nil && digest == "" && sha == "" && registry == nil && pool == nil:
		body.RevisionRef = revision
	default:
		return nil, issue(errcode.CLI001, "app.deploy-source", "")
	}
	plan.build = func(g int64, _ *client.Application) (any, error) { body.BaseGeneration = g; return body, nil }
	return plan, nil
}
