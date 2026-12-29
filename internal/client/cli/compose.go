package cli

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/compose"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/redact"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/spf13/cobra"
)

func (s *session) addComposeCommands(ctx context.Context, root *cobra.Command, groups map[string][]operation) {
	group := ensureCommand(root, "compose")
	group.Short = s.message("Review and deploy single-host Compose services", "단일 호스트 Compose 서비스 검토 및 배포")
	s.addComposeRender(root)
	cmd := ensureCommand(root, "compose validate")
	cmd.Short = s.message("Validate files and deployment support offline", "파일과 배포 지원 범위를 오프라인으로 검증")
	cmd.Use = "validate [NAME]"
	cmd.Args = cobra.MaximumNArgs(1)
	form := &planForm{FlagSet: cmd.Flags()}
	s.composeOptions(form)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := s.setOutput(""); err != nil {
			return err
		}
		name := ""
		if len(args) == 1 {
			name = args[0]
			if !resourceName.MatchString(name) {
				return usageIssue(cmd)
			}
		}
		stack, err := form.composeInput(name)
		if err != nil {
			return err
		}
		if err := s.writeValue(stack.report(), nil); err != nil {
			return err
		}
		if stack.problems.HasErrors() {
			return exitStatus(1)
		}
		return nil
	}
	if op, ok := workloadOperation(groups["spec apply"], "planSpecApply"); ok {
		s.addWorkloadForm(ctx, root, op, "compose plan", s.message("Review the generated applications without applying", "생성할 앱의 계획만 검토"), s.stackPlanOptions(true))
		s.addWorkloadForm(ctx, root, op, "compose apply", s.message("Apply a reviewed Compose declaration", "검토한 Compose 선언 적용"), s.stackPlanOptions(false))
	}
	s.addImageForms(ctx, root, groups, "compose", func(*planForm) storedImage { return storedComposeImage })
}

func (s *session) composeOptions(f *planForm) {
	f.VarP(new(singleSelector), "file", "f", s.message("One Compose YAML file (default compose.yaml)", "Compose YAML 파일 하나 (기본 compose.yaml)"))
	f.Var(new(singleSelector), "env-file", s.message("Explicit dotenv path relative to the Compose directory", "Compose 디렉터리 기준 dotenv 상대 경로"))
	f.StringArray("digest", nil, s.message("SERVICE=sha256:… for each tag-only image", "태그만 있는 이미지마다 SERVICE=sha256:…"))
	f.StringArray("secret-ref", nil, s.message("VARIABLE=SecretRef-ID, interpolated as a runtime file binding", "VARIABLE=SecretRef-ID 형식의 런타임 파일 참조"))
	f.StringArray("public-env", nil, s.message("Allow one non-sensitive variable name in the reviewed application (repeatable)", "앱 계획에 값이 공개되는 일반 변수 이름 (반복 가능)"))
	f.StringArray("volume-claim", nil, s.message("VOLUME=ClaimID, one existing unused claim per writer", "VOLUME=ClaimID 형식으로 쓰기 서비스마다 기존 미사용 볼륨 지정"))
	f.StringArray("http", nil, s.message("Treat a service's exposed port as HTTP, without publishing it", "서비스의 내부 포트를 HTTP로 해석 (외부 공개하지 않음)"))
	f.StringArray("health-path", nil, s.message("SERVICE=/ready for an HTTP readiness probe", "HTTP 준비 상태 확인에 SERVICE=/ready 지정"))
	f.StringArray("generation", nil, s.message("SERVICE=N for an existing stack application, defaults to creation", "기존 스택 앱의 세대 번호 SERVICE=N (기본 신규 생성)"))
}

func (s *session) stackPlanOptions(planOnly bool) workloadOptions {
	return func(cmd *cobra.Command, f *planForm) {
		cmd.Long = s.message("Review one server-pinned Application per service in a single specification plan. Submit and deploy each generated NAME-SERVICE separately.",
			"서비스별로 서버에 고정한 앱을 하나의 명세 계획으로 검토합니다. 생성된 NAME-SERVICE마다 이미지를 제출하고 배포하세요.")
		s.composeOptions(f)
		s.groupSelectors(f)
		s.serverSelectors(f)
		if planOnly {
			args := cmd.Args
			cmd.Args = func(cmd *cobra.Command, values []string) error {
				if err := args(cmd, values); err != nil {
					return err
				}
				return cmd.Flags().Set("dry-run", "true")
			}
		}
		f.read = func(input *request) error {
			return s.readComposePlan(f, input)
		}
	}
}

func (s *session) reviewComposeFile(f *planForm, name string) (composeInput, error) {
	stack, err := f.composeInput(name)
	if err != nil {
		return stack, err
	}
	for _, p := range stack.problems {
		_, _ = fmt.Fprintf(s.Stderr, "%s %s %s\n", p.Severity, p.Rule, cell(p.Path))
	}
	if stack.project == nil || stack.problems.HasErrors() {
		return stack, issue(errcode.CLI001, "invalid", "--file")
	}
	return stack, nil
}

func (s *session) readComposePlan(f *planForm, input *request) error {
	name, err := f.name("name")
	if err != nil {
		return err
	}
	stack, err := s.reviewComposeFile(f, name)
	if err != nil {
		return err
	}
	var group, server client.UID
	if err := f.reference(input, "group", &group); err != nil {
		return err
	}
	if err := f.reference(input, "server", &server); err != nil {
		return err
	}
	input.resolve = func(ctx context.Context, api client.ClientInterface, ids []client.UID, guard protector) (any, error) {
		lookup := workloadLookup{api, ids, s.language, guard}
		if err := stack.checkReferences(ctx, lookup, group, server); err != nil {
			return nil, err
		}
		return stack.plan(group, server)
	}
	return nil
}

type composeInput struct {
	name            string
	project         *compose.Project
	problems        compose.Problems
	secrets, claims map[string]client.UID
	digests, health map[string]string
	generations     map[string]int
	public, http    map[string]bool
}

func (f *planForm) composeInput(name string) (composeInput, error) {
	stack := composeInput{name: name}
	if err := stack.options(f); err != nil {
		return stack, err
	}
	file, _ := f.GetString("file")
	envFile, _ := f.GetString("env-file")
	if file == "" {
		file = "compose.yaml"
	}
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return stack, invalidOption("file")
	}
	defer func() { _ = root.Close() }()
	secrets := make(map[string]string, len(stack.secrets))
	for key, id := range stack.secrets {
		secrets[key] = id.String()
	}
	stack.project, stack.problems = compose.Load(root.FS(), filepath.Base(file), filepath.ToSlash(envFile), secrets)
	if stack.project != nil {
		stack.name = first(name, stack.project.Name, "stack")
		stack.review()
	}
	for i := range stack.problems {
		stack.problems[i].Path = (redact.Redactor{}).Text(stack.problems[i].Path, 512)
	}
	return stack, nil
}

func composePairs[T any](f *planForm, flag string, parse func(string) (T, bool)) (map[string]T, error) {
	items, _ := f.GetStringArray(flag)
	result := make(map[string]T, len(items))
	for _, item := range items {
		key, value, ok := strings.Cut(item, "=")
		_, exists := result[key]
		v, valid := parse(value)
		if !ok || exists || key == "" || !valid {
			return nil, invalidOption(flag)
		}
		result[key] = v
	}
	return result, nil
}

func composeNames(f *planForm, flag string, valid func(string) bool) (map[string]bool, error) {
	items, _ := f.GetStringArray(flag)
	result := make(map[string]bool, len(items))
	for _, item := range items {
		if result[item] || !valid(item) {
			return nil, invalidOption(flag)
		}
		result[item] = true
	}
	return result, nil
}

func (c *composeInput) options(f *planForm) error {
	uid := func(v string) (client.UID, bool) { id, err := requiredID(v, ""); return id, err == nil }
	var err error
	if c.secrets, err = composePairs(f, "secret-ref", uid); err != nil {
		return err
	}
	if c.claims, err = composePairs(f, "volume-claim", uid); err != nil {
		return err
	}
	if c.public, err = composeNames(f, "public-env", work.ValidRuntimeSecretKey); err != nil {
		return err
	}
	if c.http, err = composeNames(f, "http", resourceName.MatchString); err != nil {
		return err
	}
	for key := range c.secrets {
		if !work.ValidRuntimeSecretKey(key) {
			return invalidOption("secret-ref")
		}
	}
	c.digests, err = composePairs(f, "digest", func(v string) (string, bool) {
		hex, prefix := strings.CutPrefix(v, "sha256:")
		_, ok := nodeDigest(hex)
		return hex, ok && prefix
	})
	if err != nil {
		return err
	}
	c.health, err = composePairs(f, "health-path", func(v string) (string, bool) {
		return v, len(v) <= work.MaxHTTPReadinessPath && validate.HTTPProbePath(v)
	})
	if err != nil {
		return err
	}
	c.generations, err = composePairs(f, "generation", func(v string) (int, bool) {
		n, err := strconv.Atoi(v)
		return n, err == nil && n > 0 && strconv.Itoa(n) == v
	})
	return err
}

func (c *composeInput) checkReferences(ctx context.Context, l workloadLookup, group, server client.UID) error {
	if err := l.dockerServer(ctx, group, server); err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(c.claims)) {
		claim, err := l.volume(ctx, c.claims[key])
		if err != nil {
			return err
		}
		if claim.Spec.ServerRef != server {
			return invalidOption("volume-claim")
		}
	}
	for _, key := range slices.Sorted(maps.Keys(c.secrets)) {
		if err := l.runtimeSecret(ctx, c.secrets[key], "secret-ref"); err != nil {
			return err
		}
	}
	return nil
}
