package cli

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Workload commands are typed forms for the existing generated operations.
// They enter the same plan, approval, proof, apply and wait path as spec apply.
func workloadOperation(group []operation, id string) (operation, bool) {
	for _, op := range group {
		if op.ID == id && op.exposed && (op.call != nil || specialCommand(id)) {
			return op, true
		}
	}
	return operation{}, false
}

type workloadOptions func(*cobra.Command, *planForm)

func (s *session) addWorkloadForm(ctx context.Context, root *cobra.Command, op operation, path, help string, options workloadOptions) {
	cmd := ensureCommand(root, path)
	cmd.Short = help
	cmd.Use = cmd.Name() + " NAME"
	cmd.Args = cobra.MaximumNArgs(1)
	noFile := op
	noFile.body = false
	s.addOperationFlags(cmd, noFile)
	f := &planForm{FlagSet: pflag.NewFlagSet(path, pflag.ContinueOnError)}
	if op.ID == "planSpecApply" {
		f.Var(new(singleSelector), "name", s.message("Resource name", "리소스 이름"))
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 || (len(args) == 1 && f.Changed("name")) {
				return usageIssue(cmd)
			}
			if len(args) == 1 {
				return cmd.Flags().Set("name", args[0])
			}
			_, err := f.name("name")
			return err
		}
	}
	options(cmd, f)
	cmd.Flags().AddFlagSet(f.FlagSet)
	op.form = f
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if op.ID == "planSpecApply" {
			args = nil
		}
		return s.execute(ctx, cmd, args, op)
	}
}

func (s *session) groupSelectors(f *planForm) {
	f.Var(new(singleSelector), "group-id", s.message("Docker placement group ID", "Docker 배치 그룹 ID"))
	f.Var(new(singleSelector), "group-name", s.message("Exact Docker placement group name", "정확한 Docker 배치 그룹 이름"))
}

func (s *session) serverSelectors(f *planForm) {
	f.Var(new(singleSelector), "server-id", s.message("Workload server ID", "워크로드 서버 ID"))
	f.Var(new(singleSelector), "server-name", s.message("Exact workload server name", "정확한 워크로드 서버 이름"))
}

type workloadLookup struct {
	api   client.ClientInterface
	ids   []client.UID
	lang  string
	guard protector
}

func (l workloadLookup) volume(ctx context.Context, id client.UID) (client.VolumeClaim, error) {
	response, err := l.api.GetVolumeClaim(ctx, l.ids[0], l.ids[1], l.ids[2], id, &client.GetVolumeClaimParams{AcceptLanguage: &l.lang})
	if err != nil {
		return client.VolumeClaim{}, executionError(err)
	}
	item, err := reviewedResource[client.VolumeClaim](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, l.guard)
	if err != nil {
		return item, err
	}
	m := item.Metadata
	if item.Kind != "VolumeClaim" || m.Uid != id || m.Org != l.ids[0] || m.Project != l.ids[1] || m.Environment != l.ids[2] ||
		m.Generation < 1 || !resourceName.MatchString(m.Name) || item.Spec.AccessMode != "ReadWriteOnce" ||
		!nonzeroID(item.Spec.ServerRef) || validate.VolumeBytes(item.Spec.Size) == 0 {
		return client.VolumeClaim{}, issue(errcode.PLATFORM001, "response", "")
	}
	return item, nil
}

func (l workloadLookup) dockerServer(ctx context.Context, group, server client.UID) error {
	response, err := l.api.GetPlacementGroup(ctx, l.ids[0], group, &client.GetPlacementGroupParams{AcceptLanguage: &l.lang})
	if err != nil {
		return executionError(err)
	}
	item, err := reviewedResource[client.PlacementGroup](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, l.guard)
	if err != nil {
		return err
	}
	m := item.Metadata
	if item.Kind != "PlacementGroup" || m.Org != l.ids[0] || m.Uid != group || m.Generation < 1 {
		return issue(errcode.PLATFORM001, "response", "")
	}
	if item.Spec.Runtime != "docker" || !slices.Contains(item.Spec.TargetRefs, client.TargetRef{Kind: "Server", Uid: server}) {
		return invalidOption("group-id")
	}
	return nil
}

func (l workloadLookup) runtimeSecret(ctx context.Context, id client.UID, flag string) error {
	response, err := l.api.GetSecret(ctx, l.ids[0], id, &client.GetSecretParams{AcceptLanguage: &l.lang})
	if err != nil {
		return executionError(err)
	}
	item, err := reviewedResource[client.SecretRef](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, l.guard)
	if err != nil {
		return err
	}
	m, status := item.Metadata, item.Status
	if item.Kind != "SecretRef" || m.Uid != id || m.Org == nil || *m.Org != l.ids[0] || m.Generation < 1 {
		return issue(errcode.PLATFORM001, "response", "")
	}
	if m.Project == nil || *m.Project != l.ids[1] || m.Environment == nil || *m.Environment != l.ids[2] ||
		status == nil || status.Phase != "Ready" || status.Version == nil || *status.Version < 1 ||
		status.NeedsReview != nil && *status.NeedsReview {
		return invalidOption(flag)
	}
	return nil
}

func addApplicationDocument(plan *client.SpecPlan, name string, generation int, spec client.ApplicationSpec) error {
	var doc client.Declaration
	err := doc.FromApplicationDeclaration(client.ApplicationDeclaration{
		ApiVersion: "codename.example/v1alpha1", Kind: "Application", Metadata: client.InputMetadata{Name: name}, Spec: spec,
	})
	if err != nil {
		return issue(errcode.CLI001, "body", "")
	}
	if plan.BaseGenerations == nil {
		plan.BaseGenerations = make(map[string]int)
	}
	plan.BaseGenerations["Application/"+name] = generation
	plan.Documents = append(plan.Documents, doc)
	return nil
}

// A signature over an artifact is still reviewed separately. These forms
// never resolve a mutable tag or choose an arbitrary approved artifact.
type storedImage func(*client.Application) (string, error)

func (s *session) imageOptions(id string, profile func(*planForm) storedImage) workloadOptions {
	return func(cmd *cobra.Command, f *planForm) {
		gen := f.Int64("base-generation", 0, s.message("Reviewed application generation, read if omitted", "검토한 앱 세대 번호, 생략하면 자동 조회"))
		if id != "planAppRestart" {
			f.Var(new(singleSelector), "registry-id", s.message("Registry account ID", "레지스트리 계정 ID"))
			f.Var(new(singleSelector), "registry-name", s.message("Exact registry account name", "정확한 레지스트리 계정 이름"))
		}
		check := profile(f)
		f.read = func(input *request) error {
			return f.readImagePlan(cmd, input, id, *gen, check)
		}
	}
}

func (f *planForm) readImagePlan(cmd *cobra.Command, input *request, id string, gen int64, check storedImage) error {
	if f.Changed("base-generation") && gen < 1 {
		return invalidOption("base-generation")
	}
	if cmd.Flags().Changed("idempotency-key") && gen == 0 {
		return issue(errcode.CLI001, "required", "--base-generation")
	}
	var registry *client.UID
	if id == "planArtifactSubmit" || f.Changed("registry-id") || f.Changed("registry-name") {
		registry = new(client.UID)
		if err := f.reference(input, "registry", registry); err != nil {
			return err
		}
	}
	input.appPlan = &appPlanInput{generation: gen, inspect: true, build: func(g int64, app *client.Application) (any, error) {
		image, err := check(app)
		if err != nil {
			return nil, err
		}
		return storedImagePlan(id, g, image, registry)
	}}
	return nil
}

func storedImagePlan(id string, gen int64, image string, registry *client.UID) (any, error) {
	ref, err := validate.RegistryImage(image)
	if err != nil || ref.Digest == "" {
		return nil, invalidOption("digest")
	}
	digest := "sha256:" + ref.Digest
	switch id {
	case "planArtifactSubmit":
		if registry == nil {
			return nil, invalidOption("registry-id")
		}
		return client.ArtifactPlan{BaseGeneration: gen, RegistryRef: *registry, Digest: digest}, nil
	case "planAppDeploy":
		return client.DeployPlan{BaseGeneration: gen, Oci: &client.ArtifactDeployInput{Digest: digest, RegistryRef: registry}}, nil
	case "planAppRestart":
		return client.RestartPlan{BaseGeneration: gen}, nil
	}
	return nil, issue(errcode.CLI001, "arguments", "")
}

func (s *session) addImageForms(ctx context.Context, root *cobra.Command, groups map[string][]operation, prefix string, profile func(*planForm) storedImage) {
	for _, form := range []struct{ id, group, help string }{
		{"planArtifactSubmit", "artifact submit", s.message("Submit the declared image digest for review", "선언한 이미지 다이제스트 검토 요청")},
		{"planAppDeploy", "app deploy", s.message("Deploy the approved pinned image", "승인된 고정 이미지 배포")},
		{"planAppRestart", "app restart", s.message("Review a restart, including any service interruption", "서비스 중단 여부를 포함한 재시작 검토")},
	} {
		if op, ok := workloadOperation(groups[form.group], form.id); ok {
			_, verb, _ := strings.Cut(form.group, " ")
			s.addWorkloadForm(ctx, root, op, prefix+" "+verb, form.help, s.imageOptions(form.id, profile))
		}
	}
}

func applicationSpecJSON(app *client.Application) (json.RawMessage, error) {
	raw, err := json.Marshal(app.Spec)
	if err != nil {
		return nil, issue(errcode.PLATFORM001, "response", "")
	}
	return raw, nil
}
