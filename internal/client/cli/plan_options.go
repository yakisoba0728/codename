package cli

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// A form is a second input format for a published operation. Both formats
// reach the same generated client, diff, approval, MFA and wait logic.
type planForm struct {
	*pflag.FlagSet
	read func(*request) error
}

func (f *planForm) active() bool {
	// The command parses a shared flag set, so the original's NFlag is zero.
	changed := false
	f.VisitAll(func(flag *pflag.Flag) { changed = changed || flag.Changed })
	return changed
}

func (s *session) planOptions(cmd *cobra.Command, id string) *planForm {
	f := &planForm{FlagSet: pflag.NewFlagSet(id, pflag.ContinueOnError)}
	var example string
	switch id {
	case "planAppDeploy", "planArtifactSubmit", "planAppScale", "planAppRestart", "planReleaseRollback":
		example = s.appPlanOptions(cmd, f, id)
	case "planAppDelete":
		// Archiving is destructive. Require the generation the user reviewed.
		gen := f.Int("base-generation", 0, s.message("Reviewed generation from app status", "app status에서 검토한 앱 세대 번호"))
		f.read = func(input *request) error {
			if *gen < 1 {
				return invalidOption("base-generation")
			}
			return input.encodePlan(client.BaseGeneration{BaseGeneration: *gen})
		}
		example = "<app-id> --base-generation 7"
	case "planResolveHeldOperation":
		example = s.heldPlanOptions(f)
	case "planNotificationSet":
		example = s.notificationPlanOptions(cmd, f)
	case "planBackupDestination", "planBackupPolicySet", "planBackupCreate", "planBackupVerify":
		example = s.backupOptions(cmd, f, id)
	case "planSecretBind", "planSecretRevoke":
		example = s.secretPlanOptions(cmd, f, id)
	case "planProjectCreate", "planEnvironmentCreate", "planPlacementGroupSet", "planRegistrySet", "planRouteSet":
		example = s.resourcePlanOptions(f, id)
	default:
		return nil
	}
	cmd.Flags().AddFlagSet(f.FlagSet)
	cmd.Example = "  " + cmd.CommandPath() + " " + example + " --dry-run\n" + cmd.Example
	return f
}

var resourceName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func invalidOption(name string) error { return issue(errcode.CLI001, "invalid", "--"+name) }

func (f *planForm) uid(name string) (client.UID, error) {
	value, _ := f.GetString(name)
	return requiredID(value, "--"+name)
}

func (f *planForm) optionalUID(name string) (*client.UID, error) {
	if !f.Changed(name) {
		return nil, nil
	}
	id, err := f.uid(name)
	return &id, err
}

func (f *planForm) name(name string) (string, error) {
	v, _ := f.GetString(name)
	if v == "" {
		return "", issue(errcode.CLI001, "required", "--"+name)
	}
	if !resourceName.MatchString(v) {
		return "", invalidOption(name)
	}
	return v, nil
}

func (input *request) encodePlan(body any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return issue(errcode.CLI001, "arguments", "")
	}
	input.body = data
	return nil
}

// app create always describes one new application. Updates to arbitrary
// multi-service declarations stay in spec apply and cannot be overwritten here.
func (s *session) addAppCreate(ctx context.Context, root *cobra.Command, group []operation) {
	for _, op := range group {
		if op.ID != "planSpecApply" || !op.exposed || op.call == nil {
			continue
		}
		cmd := ensureCommand(root, "app create")
		cmd.Use = "create NAME"
		cmd.Short = s.message("Create an HTTP application from an image", "이미지로 HTTP 앱 만들기")
		cmd.Long = s.message("Create one replicated web service using the review flow of spec apply. Deploy it with app deploy.",
			"spec apply의 검토 절차로 복제형 웹 서비스 하나를 만듭니다. 실행하려면 app deploy로 배포하세요.")
		cmd.Example = "  codename app create hello --image registry.example.test/team/hello:latest --group-id " + exampleID + " --port 8080 --dry-run"
		noFile := op
		noFile.body = false
		s.addOperationFlags(cmd, noFile)
		f := &planForm{FlagSet: pflag.NewFlagSet("create", pflag.ContinueOnError)}
		f.String("name", "", s.message("New application name", "새 앱 이름"))
		f.String("image", "", s.message("Registry host and repository, with an optional tag or digest", "레지스트리 호스트와 저장소, 선택 태그 또는 다이제스트"))
		f.String("group-id", "", s.message("Placement group ID", "배치 그룹 ID"))
		f.String("group-name", "", s.message("Exact placement group name", "배치 그룹 이름과 정확히 일치"))
		f.Int("port", 8080, s.message("HTTP port inside the container", "컨테이너 내부 HTTP 포트"))
		f.Int("replicas", 1, s.message("Initial replicas", "초기 복제 수"))
		f.String("health-path", "", s.message("HTTP readiness path such as /health", "준비 상태 확인 경로 (예 /health)"))
		f.read = func(input *request) error { return f.readApplication(cmd, input) }
		cmd.Flags().AddFlagSet(f.FlagSet)
		op.form = f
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
		cmd.RunE = func(cmd *cobra.Command, _ []string) error { return s.execute(ctx, cmd, nil, op) }
		return
	}
}

func (f *planForm) readApplication(cmd *cobra.Command, input *request) error {
	image, _ := f.GetString("image")
	port, _ := f.GetInt("port")
	replicas, _ := f.GetInt("replicas")
	health, _ := f.GetString("health-path")
	name, err := f.name("name")
	if err != nil {
		return err
	}
	if _, err := validate.RegistryImage(image); err != nil {
		return invalidOption("image")
	}
	if port < 1 || port > 65535 {
		return invalidOption("port")
	}
	if replicas < 1 || replicas > 100 {
		return invalidOption("replicas")
	}
	web := client.ApplicationService{Type: "web", Availability: "replicated", Ports: &[]client.ServicePort{{Name: "http", Port: port, Protocol: "http"}}}
	if f.Changed("health-path") {
		if len(health) > 1024 || !validate.HTTPProbePath(health) {
			return invalidOption("health-path")
		}
		web.Probes = &client.ServiceProbes{Readiness: &client.Probe{HttpGet: &client.ProbeHTTP{Path: health}, Interval: 10, Timeout: 3}}
	}
	app := client.ApplicationDeclaration{ApiVersion: "codename.example/v1alpha1", Kind: "Application",
		Metadata: client.InputMetadata{Name: name}, Spec: client.ApplicationSpec{
			Source: &client.AppSource{Image: &image}, Services: map[string]client.ApplicationService{"web": web},
			Placements: []client.Placement{{Name: "default", Service: "web", Replicas: replicas}},
		}}
	if err := f.reference(input, "group", &app.Spec.Placements[0].GroupRef); err != nil {
		return err
	}
	input.prepare = func() (any, error) {
		var document client.Declaration
		if err := document.FromApplicationDeclaration(app); err != nil {
			return nil, usageIssue(cmd)
		}
		return client.SpecPlan{Documents: []client.Declaration{document}, BaseGenerations: map[string]int{"Application/" + name: 0}}, nil
	}
	return nil
}
