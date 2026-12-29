package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

// First run spans several trust boundaries. Only the local setup command
// creates the first administrator. All management steps use a saved human
// session, and each invocation pins the session and its exact scope.
type firstRun struct {
	*session
	saved                     SavedContext
	link                      Connection
	api                       client.ClientInterface
	guard                     protector
	org, project, environment client.UID
	summary                   firstRunSummary
}

type firstRunSummary struct {
	Context            string `json:"context"`
	Organization       string `json:"organization,omitempty"`
	Project            string `json:"project,omitempty"`
	Environment        string `json:"environment,omitempty"`
	Registry           string `json:"registry,omitempty"`
	RegistryGeneration int64  `json:"registryGeneration,omitempty"`
	ImageRepository    string `json:"imageRepository,omitempty"`
	Server             string `json:"server,omitempty"`
	ServerPhase        string `json:"serverPhase,omitempty"`
	Target             string `json:"target,omitempty"`
	Enrollment         string `json:"enrollment,omitempty"`
	EnrollmentExpiry   string `json:"enrollmentExpiry,omitempty"`
	Group              string `json:"group,omitempty"`
	Application        string `json:"application,omitempty"`
	Phase              string `json:"phase,omitempty"`
	ReleasePhase       string `json:"releasePhase,omitempty"`
	ReadyReplicas      *int   `json:"readyReplicas,omitempty"`
	ActiveRevision     string `json:"activeRevision,omitempty"`
	RollbackRevision   string `json:"rollbackRevision,omitempty"`
	Digest             string `json:"digest,omitempty"`
	Next               string `json:"next"`
}

type firstRunOptions struct {
	org, project, env                                     string
	server, group, registry, image                        string
	joinDir, address, installation, publicKey, statusFile string
	trustGeneration                                       uint64
	digest, rollback                                      string
}

func (s *session) firstRunCommand(ctx context.Context) *cobra.Command {
	var in firstRunOptions
	root := &cobra.Command{
		Use: "first-run", Short: s.message("Sign in and prepare a project for the first Docker deployment", "로그인하고 첫 Docker 배포용 프로젝트 준비"),
		Long: s.message("Use a saved human context, or sign in with --local or --ssh and a named --context. Review each missing resource separately. Use status for read-only checks, join and approve for a new node, and hello for a signed deployment. Clear server, token and scope overrides. Only status accepts --non-interactive. Output supports table, json and yaml.",
			"사람 계정으로 로그인한 컨텍스트를 사용합니다. 처음이면 --local 또는 --ssh와 --context로 로그인하세요. 없는 리소스를 하나씩 검토합니다. 조회는 status, 새 노드는 join과 approve, 서명한 배포는 hello를 사용하세요. 서버·토큰·범위 재지정을 해제하세요. --non-interactive는 status에서만 사용할 수 있습니다. 출력은 table, json, yaml을 지원합니다."),
		Example: "  codename first-run --local --context team --account owner --image registry.example.test/team/hello:v1\n" +
			"  codename first-run --context team\n  codename first-run status -o json",
	}
	flags := root.Flags()
	flags.Bool("local", false, s.t("auth.local"))
	s.addSSHFlags(root)
	flags.String("account", "owner", s.message("Account for a new local or SSH login", "새 로컬·SSH 로그인 계정"))
	flags.StringVar(&in.org, "org-name", "default", s.message("Existing organization name", "기존 조직 이름"))
	flags.StringVar(&in.project, "project-name", "storefront", s.message("Project to select or create", "선택하거나 생성할 프로젝트"))
	flags.StringVar(&in.env, "environment-name", "staging", s.message("Environment to select or create", "선택하거나 생성할 환경"))
	s.helloFlags(root, &in, true)
	s.bindFirstRun(ctx, root, &in, (*firstRun).prepare)
	root.AddCommand(s.firstRunJoinCommand(ctx), s.firstRunApproveCommand(ctx), s.firstRunHelloCommand(ctx), s.firstRunStatusCommand(ctx))
	return root
}

func (s *session) firstRunServerFlag(cmd *cobra.Command, in *firstRunOptions) {
	cmd.Flags().StringVar(&in.server, "server-name", "node-2", s.message("Workload server name", "워크로드 서버 이름"))
}

func (s *session) firstRunRegistryFlags(cmd *cobra.Command, in *firstRunOptions, allowImage bool) {
	cmd.Flags().StringVar(&in.registry, "registry-name", "images", s.message("Registry name for Hello", "Hello에 사용할 레지스트리 이름"))
	if allowImage {
		cmd.Flags().StringVar(&in.image, "image", "", s.message("Register a public repository by image name (host/repository[:tag])", "공개 저장소를 이미지 이름으로 등록 (호스트/저장소[:태그])"))
	}
}

type firstRunStep func(*firstRun, context.Context, firstRunOptions) error

func (s *session) bindFirstRun(ctx context.Context, cmd *cobra.Command, in *firstRunOptions, step firstRunStep) {
	// Do not echo unknown flags or positional tokens that may contain credentials.
	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, _ error) error { return usageIssue(cmd) })
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 {
			return usageIssue(cmd)
		}
		return nil
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := s.setOutput(""); err != nil {
			return err
		}
		if err := s.validateFirstRun(cmd, *in); err != nil {
			return err
		}
		if err := s.firstRunLogin(ctx, cmd); err != nil {
			return err
		}
		run := &firstRun{session: s}
		if err := run.connectHuman(ctx); err != nil {
			return err
		}
		defer run.link.Credential.Destroy()
		if cmd.Name() != "first-run" {
			if err := run.savedScope(ctx, cmd.Name() == "status"); err != nil {
				return err
			}
		}
		if err := step(run, ctx, *in); err != nil {
			return err
		}
		return s.writeValue(run.summary, run.guard)
	}
}

func (s *session) validateFirstRun(cmd *cobra.Command, in firstRunOptions) error {
	if s.output == "ndjson" {
		return invalidOption("output")
	}
	if cmd.Name() != "status" && !s.canConfirm() {
		return issue(errcode.CLI001, "first.terminal", "")
	}
	for _, key := range []string{"CODENAME_TOKEN", "CODENAME_ORG", "CODENAME_PROJECT", "CODENAME_ENVIRONMENT"} {
		if s.Getenv(key) != "" {
			return issue(errcode.CLI001, "first.override", key)
		}
	}
	for _, key := range []string{"org", "project", "environment"} {
		if cmd.Flags().Changed(key) {
			return issue(errcode.CLI001, "first.override", "--"+key)
		}
	}
	for _, key := range []string{"org-name", "project-name", "environment-name", "server-name", "group-name", "registry-name"} {
		if cmd.Flags().Lookup(key) != nil {
			value, _ := cmd.Flags().GetString(key)
			if !resourceName.MatchString(value) {
				return invalidOption(key)
			}
		}
	}
	if cmd.Flags().Changed("image") {
		if ref, err := validate.RegistryImage(in.image); err != nil || ref.Digest != "" {
			return invalidOption("image")
		}
	}
	return in.validateStep(cmd)
}

func (s *session) firstRunLogin(ctx context.Context, cmd *cobra.Command) error {
	flags := cmd.Flags()
	local, _ := flags.GetBool("local")
	login := local || flags.Changed("ssh")
	// A first SSH login must bind the independent management CA to its
	// origin via CODENAME_SERVER. Never accept a different server override.
	if server := s.Getenv("CODENAME_SERVER"); server != "" && (!login || server != localManagementOrigin) {
		return issue(errcode.CLI001, "first.override", "CODENAME_SERVER")
	}
	if !login {
		for _, key := range []string{"account", "server", "ssh-identity", "ssh-remote-port", "ssh-fingerprint"} {
			if flags.Changed(key) {
				return usageIssue(cmd)
			}
		}
		if s.Getenv("CODENAME_CA_FILE") != "" {
			return issue(errcode.CLI001, "first.override", "CODENAME_CA_FILE")
		}
		return nil
	}
	if !flags.Changed("context") || s.context == "" || s.PrepareLogin == nil || s.ReadSecret == nil {
		return issue(errcode.CLI001, "required", "--context")
	}
	if s.server != "" && s.server != localManagementOrigin {
		return issue(errcode.CLI001, "first.override", "--server")
	}
	// The same CA and SSH host-pin checks, login challenge, no-echo prompts
	// and atomic keyring publication as auth login. Never forward credentials.
	loginSession := *s
	loginSession.server = localManagementOrigin
	loginSession.Stdout = io.Discard
	return loginSession.human(ctx, cmd, true)
}

func (w *firstRun) connectHuman(ctx context.Context) error {
	saved, err := w.selected(ctx)
	if err != nil || saved.Name == "" || saved.CredentialRef == "" || w.NewClient == nil {
		return issue(errcode.AUTH001, "first.login", "")
	}
	link, err := w.connect(ctx, saved, w.scopes(saved), jsonType)
	if err != nil {
		return err
	}
	w.link, w.guard, w.saved = link, guardFor(link), saved
	if len(w.guard) != 1 || !strings.HasPrefix(w.guard[0], "cdn_session_") {
		link.Credential.Destroy()
		return issue(errcode.AUTH001, "first.login", "")
	}
	w.api, err = w.NewClient(ctx, link)
	if err != nil || w.api == nil {
		link.Credential.Destroy()
		return cliConnectionError(err)
	}
	if err := w.checkAccess(ctx); err != nil {
		link.Credential.Destroy()
		return err
	}
	w.summary.Context = saved.Name
	return nil
}

func (w *firstRun) checkAccess(ctx context.Context) error {
	current, err := getFirst[client.SessionStatus](ctx, w, "getSession", nil, client.GetSessionParams{AcceptLanguage: &w.language})
	if err != nil {
		return err
	}
	if !current.MfaVerified || !current.ExpiresAt.After(w.reviewTime()) || !nonzeroID(current.SubjectRef) || current.CsrfToken != nil {
		return issue(errcode.AUTH001, "first.login", "")
	}
	access, err := getFirst[client.AccessStatus](ctx, w, "getAccess", nil, client.GetAccessParams{AcceptLanguage: &w.language})
	if err != nil {
		return err
	}
	if !access.AdminMfaConfigured || access.PublicExposure || access.AccessProfile != "local" || access.ManagementOrigin != w.link.Origin ||
		access.WriteLockReason != nil || access.RestoreLocked != nil && *access.RestoreLocked || access.UpgradeFailureLocked != nil && *access.UpgradeFailureLocked {
		return issue(errcode.CLI001, "first.access", "")
	}
	return nil
}

func firstOperation(id string) (operation, error) {
	for _, op := range operations {
		if op.ID == id && op.exposed && op.call != nil {
			return op, nil
		}
	}
	return operation{}, issue(errcode.CLI001, "unavailable", "")
}

// Reuse the generated parameter decoding and reply ownership of ordinary
// read commands. reviewedResource or scanNamedPages consumes each response.
func (w *firstRun) read(ctx context.Context, action string, ids []client.UID, params any) (reply, error) {
	op, err := firstOperation(action)
	if err != nil || op.Flow != "read" || len(op.paths) != len(ids) {
		return reply{}, issue(errcode.CLI001, "unavailable", "")
	}
	data, err := json.Marshal(params)
	if err != nil {
		return reply{}, err
	}
	return op.call(ctx, w.api, request{ids: ids, params: data})
}

func getFirst[T any](ctx context.Context, w *firstRun, action string, ids []client.UID, params any) (T, error) {
	response, err := w.read(ctx, action, ids, params)
	if err != nil {
		var zero T
		return zero, executionError(err)
	}
	return reviewedResource[T](response, w.guard)
}

// plan invokes the published operation and the ordinary plan confirmation,
// approval, MFA and wait path. The private command has no caller-settable
// flags, so there is no blanket --yes or silent acceptance of a later step.
func (w *firstRun) plan(ctx context.Context, action string, ids []client.UID, body any) error {
	op, err := firstOperation(action)
	if err != nil || op.Flow != "plan-apply" || len(op.paths) != len(ids) {
		return issue(errcode.CLI001, "unavailable", "")
	}
	cmd := &cobra.Command{}
	w.addConfirmationFlags(cmd)
	input := request{ids: ids}
	params := map[string]any{"Accept-Language": w.language}
	if err := setRequestHeaders(cmd, op, &input, params); err != nil {
		return err
	}
	if err := input.encodePlan(body); err != nil {
		return err
	}
	if !w.guard.safe(input.body) {
		return issue(errcode.CLI001, "arguments", "")
	}
	input.params, err = json.Marshal(params)
	if err != nil {
		return err
	}
	response, err := op.call(ctx, w.api, input)
	if err != nil {
		return executionError(err)
	}
	data, err := readJSON(response, w.guard)
	if err != nil {
		return err
	}
	defer clear(data)
	plan, err := reviewedPlan(data, w.link.Organization)
	if err != nil {
		return err
	}
	if !validFirstPlan(plan, ids, w.reviewTime()) {
		return issue(errcode.PLAN001, "first.plan", "")
	}
	// No step takes secret input. Show the exact public request beside the
	// server diff so the operator can review names, addresses and digests.
	if _, err := fmt.Fprintln(w.Stderr, op.Command, string(input.body), plan.Status.Risk, plan.Status.ExpiresAt.UTC().Format(time.RFC3339)); err != nil {
		return issue(errcode.CLI001, "first.terminal", "")
	}
	interactive := *w.session
	interactive.Stdout, interactive.output = io.Discard, "table"
	err = interactive.completePlan(ctx, cmd, w.api, w.link, data, input, w.guard)
	var f *failure
	if errors.As(err, &f) && f.text == "required" && f.flag == "--yes" {
		return issue(errcode.CLI001, "first.declined", "")
	}
	return err
}

func validFirstPlan(plan client.ChangePlan, ids []client.UID, now time.Time) bool {
	if plan.Kind != "ChangePlan" || plan.Status == nil || plan.Status.OperationRef != nil ||
		!plan.Status.ExpiresAt.After(now) || plan.Status.Phase != client.ChangePlanStatusPhaseReady && !awaitingApproval(plan) {
		return false
	}
	if len(ids) == 4 && (plan.Spec.SubjectRef.Kind != client.SubjectRefKindApplication || plan.Spec.SubjectRef.Uid != ids[3]) {
		return false
	}
	for i, scope := range []*client.UID{plan.Metadata.Org, plan.Metadata.Project, plan.Metadata.Environment} {
		if i < len(ids) {
			if scope == nil || *scope != ids[i] || !nonzeroID(*scope) {
				return false
			}
		} else if scope != nil {
			return false
		}
	}
	return true
}

func (w *firstRun) confirm(ctx context.Context, message string) error {
	if _, err := fmt.Fprintln(w.Stderr, message); err != nil || !w.canConfirm() {
		return issue(errcode.CLI001, "first.terminal", "")
	}
	ok, err := w.ConfirmChange(ctx)
	if !ok || err != nil || ctx.Err() != nil {
		return issue(errcode.CLI001, "first.declined", "")
	}
	return nil
}

func (w *firstRun) next(step, en, ko string) {
	w.summary.Next = step
	_, _ = fmt.Fprintln(w.Stderr, w.message(en, ko))
}
