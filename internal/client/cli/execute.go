package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

const (
	jsonType   = "application/json"
	ndjsonType = "application/x-ndjson"
	waitLimit  = 10 * time.Minute
)

var cursorPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func validCursor(value string) bool {
	return len(value) <= 1024 && cursorPattern.MatchString(value)
}

func (s *session) addOperationFlags(cmd *cobra.Command, op operation) {
	flags := cmd.Flags()
	for _, name := range op.paths {
		flags.String(name, "", s.t("ui.required-resource-id"))
	}
	if len(op.paths) == 4 && op.paths[3] == "app-id" {
		flags.String("app-name", "", s.message("Exact application name in the selected environment, also accepted as a positional argument", "선택한 환경의 앱 이름, 위치 인자로도 지정 가능"))
	}
	for _, query := range op.query {
		label := s.t("ui.filter") + " (" + query.wire + ")"
		if op.ID == "listAudit" && query.wire == "action" {
			label = s.t("audit.action")
		}
		if query.kind == "bool" {
			flags.Bool(query.flag, false, label)
		} else {
			flags.String(query.flag, "", label)
		}
	}
	s.addRequestInputFlags(cmd, op)
	if network := networkFlag(op); network != "" {
		flags.String(network, "", s.t("ui.network-provider"))
	}
	if op.Flow == "plan-apply" {
		flags.Bool("dry-run", false, s.t("ui.generate-a-plan"))
		s.addConfirmationFlags(cmd)
	}
	s.addOperationSpecificFlags(cmd, op.ID)
}

// addRequestInputFlags registers the flags that supply request input: stdin
// and file bodies, request keys, the reviewed plan digest and MFA proofs.
func (s *session) addRequestInputFlags(cmd *cobra.Command, op operation) {
	flags := cmd.Flags()
	if op.body || op.ID == "planSecretSet" || sessionCommand(op.ID) {
		flags.Bool("from-stdin", false, s.t("ui.read-request-input-from-stdin"))
	}
	if slices.Contains(op.headers, "Idempotency-Key") || op.ID == "planSecretSet" || op.ID == "applyChangePlan" {
		flags.String("idempotency-key", "", s.t("ui.reuse-a-request-key"))
	}
	if slices.Contains(op.headers, "If-Match") {
		s.addPlanDigestFlags(cmd)
	}
	if op.body && (automaticMFA(op.ID) || op.Flow == "plan-apply" || slices.Contains(op.headers, "Codename-Step-Up")) {
		flags.String("request-file", "", s.t("ui.read-request-input-from-file"))
	}
	if automaticMFA(op.ID) {
		flags.Bool("totp-stdin", false, s.t("ui.read-totp-code-from-stdin"))
	}
	if slices.Contains(op.headers, "Codename-Step-Up") && op.Flow != "plan-apply" && op.ID != "applyChangePlan" {
		flags.Bool("step-up-stdin", false, s.t("ui.read-a-one-time-step-up-proof-from-stdin"))
		flags.String("step-up-file", "", s.t("ui.read-a-one-time-step-up-proof-from-a-private-file"))
	}
}

// addOperationSpecificFlags registers flags that only one operation accepts.
func (s *session) addOperationSpecificFlags(cmd *cobra.Command, id string) {
	flags := cmd.Flags()
	switch id {
	case "planNotificationTest":
		flags.Int("base-generation", 0, s.message("Channel generation from notification show", "notification show에서 확인한 채널 세대"))
	case "approveEnrollment":
		flags.String("fingerprint", "", s.t("enrollment.fingerprint"))
		flags.String("return-request-file", "", s.t("enrollment.return-file"))
		flags.Uint64("trust-generation", 0, s.t("enrollment.trust-generation"))
		flags.String("target-id", "", s.t("ui.enrollment-target-id"))
		flags.String("target-kind", "Server", s.t("ui.enrollment-target-kind"))
		flags.Bool("totp-stdin", false, s.t("ui.read-totp-code-from-stdin"))
	case "releaseAgentQuarantine":
		flags.String("incident-id", "", s.message("Required quarantine incident ID", "필수 격리 사건 ID"))
	case "diffSpec":
		flags.Bool("exit-code", false, s.t("ui.exit-10-when-there-are-changes"))
	case "streamOperation":
		flags.Duration("timeout", waitLimit, s.t("ui.maximum-wait-duration"))
	case "applyChangePlan":
		s.addApplyFlags(cmd)
	case "planSecretSet":
		s.addSecretFlags(cmd)
	case "createToken":
		s.addNodeConfigFlags(cmd)
		flags.String("credential-ref", "", s.message("Keyring credential name", "키링 자격 이름"))
		flags.String("kind", "", s.t("ui.token-kind"))
		flags.String("target-kind", "", s.t("ui.enrollment-target-kind"))
		flags.String("target-id", "", s.t("ui.enrollment-target-id"))
		flags.StringSlice("roles", nil, s.t("ui.enrollment-roles"))
		flags.Duration("ttl", 0, s.t("ui.enrollment-ttl"))
		flags.String("credential-file", "", s.t("ui.write-credential-file"))
	case "startLogin":
		flags.Bool("local", false, s.t("auth.local"))
		s.addSSHFlags(cmd)
	case "planServerAdd":
		s.addTailnetFlags(cmd)
		flags.String("name", "", s.t("fleet.name"))
		flags.StringSlice("roles", []string{"workload"}, s.t("ui.enrollment-roles"))
		flags.String("private-address", "", s.t("fleet.address"))
	case "planServerRemove":
		flags.String("name", "", s.t("fleet.retire-name"))
	case "planAgentRevoke":
		flags.String("server-id", "", s.t("fleet.retire-server"))
		flags.Bool("compromised", false, s.t("fleet.compromised"))
	case "reauthenticate":
		flags.String("proof-file", "", s.t("ui.write-proof-file"))
	}
}

func networkFlag(op operation) string {
	return strings.TrimPrefix(op.Flags["body.spec.network.provider"], "--")
}

func (s *session) execute(ctx context.Context, cmd *cobra.Command, args []string, op operation) error {
	if op.ID == "streamOperation" || op.ID == "applyChangePlan" || op.Flow == "plan-apply" {
		if err := validateWait(cmd); err != nil {
			return err
		}
	}
	saved, err := s.commandContext(ctx, cmd, op.ID == "startLogin")
	if err != nil {
		return err
	}
	if err := s.setOutput(saved.Output); err != nil {
		return err
	}
	scopes := s.scopes(saved)
	params, err := s.parameters(cmd, op, scopes)
	if err != nil {
		return err
	}
	input, err := s.input(cmd, args, op, scopes, params)
	if err != nil {
		return err
	}
	defer clear(input.body)
	defer clear(input.params)
	if err := s.checkTokenCredentialRef(cmd, op, input.body); err != nil {
		return err
	}
	accept, err := s.accept(op, params)
	if err != nil {
		return err
	}
	link, err := s.operationConnection(ctx, cmd, op, saved, scopes, accept)
	if err != nil {
		return err
	}
	defer link.Credential.Destroy()
	guard := guardFor(link)
	if op.ID == "planNotificationSet" {
		guard = protectNotificationEndpoint(guard, input.body)
	}
	if s.NewClient == nil {
		return issue(errcode.PLATFORM001, "connection", "")
	}
	api, err := s.NewClient(ctx, link)
	if err != nil || api == nil {
		return cliConnectionError(err)
	}
	return s.runOperation(ctx, cmd, op, api, link, saved, input, guard)
}

// checkTokenCredentialRef validates createToken when the issued credential is
// stored in the keyring instead of a credential file.
func (s *session) checkTokenCredentialRef(cmd *cobra.Command, op operation, body []byte) error {
	if op.ID != "createToken" || !cmd.Flags().Changed("credential-ref") {
		return nil
	}
	if cmd.Flags().Changed("credential-file") {
		return issue(errcode.CLI001, "arguments", "")
	}
	return s.validateTokenRequest(cmd, body)
}

func (s *session) runOperation(ctx context.Context, cmd *cobra.Command, op operation, api client.ClientInterface,
	link Connection, saved SavedContext, input request, guard protector) error {
	if len(input.names) > 0 {
		if err := s.resolveNames(ctx, api, link, input, guard); err != nil {
			return err
		}
	}
	if input.prepare != nil {
		body, err := input.prepare()
		if err != nil {
			return err
		}
		if err = input.encodePlan(body); err != nil {
			return err
		}
		defer clear(input.body)
	}
	if input.appPlan != nil {
		data, err := s.resolveAppPlan(ctx, api, link, input, guard)
		if err != nil {
			return err
		}
		defer clear(data)
		input.body = data
	}
	if input.enrollment != nil {
		return s.approveEnrollment(ctx, cmd, api, input, guard)
	}
	if input.retirement != nil {
		body, err := input.retirement.body(ctx, api, s.language, guard)
		if err != nil {
			return err
		}
		defer clear(body)
		input.body = body
	}
	if op.ID == "reauthenticate" && cmd.Flags().Changed("proof-file") {
		return s.actionProof(ctx, cmd, api, input.body, guard)
	}
	if sessionCommand(op.ID) {
		return s.authenticate(ctx, api, op, saved, link, input.body, guard)
	}
	if err := s.preflightTailnet(ctx, cmd, api, input, guard); err != nil {
		return err
	}
	err := s.invokeWithProof(ctx, cmd, op, api, link, input, guard)
	if op.ID == "logout" {
		return errors.Join(err, s.clearSavedSession(ctx, saved))
	}
	return err
}

func (s *session) operationConnection(ctx context.Context, cmd *cobra.Command, op operation, saved SavedContext, scopes map[string]string, accept string) (Connection, error) {
	if sessionCommand(op.ID) && !cmd.Flags().Changed("proof-file") && (s.SaveSession == nil || op.ID != "startLogin" && saved.CredentialRef == "") {
		return Connection{}, issue(errcode.CLI001, "session-context", "--context")
	}
	if op.ID == "startLogin" {
		return s.loginConnection(cmd, saved, scopes, accept)
	}
	return s.connect(ctx, saved, scopes, accept)
}

func (s *session) parameters(cmd *cobra.Command, op operation, scopes map[string]string) (map[string]any, error) {
	params := map[string]any{"Accept-Language": s.language}
	for _, query := range op.query {
		if err := queryParameter(cmd, query, scopes, params); err != nil {
			return nil, err
		}
	}
	return params, validateScopes(scopes)
}

func validateScopes(scopes map[string]string) error {
	for _, scope := range []string{"org-id", "project-id", "environment-id"} {
		if value := scopes[scope]; value != "" && validate.UUID(value) != nil {
			return issue(errcode.CLI001, "invalid", "--"+scope)
		}
	}
	return nil
}

// queryParameter reads one query flag, falling back to the saved scope, and
// records the parsed value in params. An unset empty value is skipped.
func queryParameter(cmd *cobra.Command, query queryFlag, scopes map[string]string, params map[string]any) error {
	if query.wire == "Codename-Step-Up" {
		return nil
	}
	scope := queryScope(query.wire)
	value := scopes[scope]
	changed := cmd.Flags().Changed(query.flag)
	if changed {
		value = cmd.Flags().Lookup(query.flag).Value.String()
	}
	if query.wire == "If-Match" && !validPlanETag(value) {
		return issue(errcode.CLI001, "invalid", "--if-match")
	}
	if value == "" && !changed {
		return nil
	}
	parsed, err := parseFlag(query, value)
	if err != nil {
		return err
	}
	params[query.wire] = parsed
	if scope != "" {
		scopes[scope] = value
	}
	return nil
}

func queryScope(wire string) string {
	switch wire {
	case "organizationRef":
		return "org-id"
	case "projectRef":
		return "project-id"
	case "environmentRef":
		return "environment-id"
	default:
		return ""
	}
}

func parseFlag(flag queryFlag, value string) (any, error) {
	invalid := issue(errcode.CLI001, "invalid", "--"+flag.flag)
	if value == "" || (flag.wire == "cursor" || flag.wire == "pageToken") && !validCursor(value) {
		return nil, invalid
	}
	switch flag.kind {
	case "int":
		number, err := strconv.Atoi(value)
		if err != nil || number < 1 || flag.wire == "limit" && number > 1000 {
			return nil, invalid
		}
		return number, nil
	case "bool":
		return value == "true", nil
	case "uid":
		if validate.UUID(value) != nil {
			return nil, invalid
		}
	case "timestamp":
		if _, err := time.Parse(time.RFC3339, value); err != nil {
			return nil, invalid
		}
	case "strings":
		return strings.Split(value, ","), nil
	}
	return value, nil
}

func (s *session) input(cmd *cobra.Command, args []string, op operation, scopes map[string]string, params map[string]any) (request, error) {
	if s.StdinTTY && (sessionCommand(op.ID) && cmd.Flags().Changed("from-stdin") || cmd.Flags().Changed("step-up-stdin")) {
		return request{}, issue(errcode.CLI001, "secret-terminal", "")
	}
	if op.ID == "applyChangePlan" {
		return s.applyRequest(cmd, args)
	}
	if op.ID == "planSecretSet" {
		return s.secretRequest(cmd, args, scopes)
	}
	if op.ID == "planServerAdd" && cmd.Flags().Changed("join-operation") {
		return tailnetResumeInput(cmd, args, scopes)
	}
	input, err := pathInputs(cmd, args, op.paths, scopes)
	if err != nil {
		return request{}, err
	}
	if op.ID == "approveEnrollment" && reviewedEnrollment(cmd) {
		return enrollmentRequest(cmd, input)
	}
	if err := fillRequest(cmd, op, &input, params); err != nil {
		clear(input.body)
		return request{}, err
	}
	input.params, err = json.Marshal(params)
	return input, err
}

func fillRequest(cmd *cobra.Command, op operation, input *request, params map[string]any) error {
	if op.ID == "listAudit" {
		var err error
		input.auditAction, err = auditActionFilter(params)
		if err != nil {
			return err
		}
	}
	if err := setRequestHeaders(cmd, op, input, params); err != nil {
		return err
	}
	if op.ID == "logout" && !cmd.Flags().Changed("from-stdin") {
		input.body = []byte("{}")
	} else if op.body || sessionCommand(op.ID) {
		if err := readOperationBody(cmd, op, input); err != nil {
			return err
		}
	}
	if len(input.names) != 0 && cmd.Flags().Changed("idempotency-key") {
		return issue(errcode.CLI001, "ref.retry", "--"+input.names[0].kind+"-id")
	}
	return nil
}

func setRequestHeaders(cmd *cobra.Command, op operation, input *request, params map[string]any) error {
	if slices.Contains(op.headers, "Idempotency-Key") {
		key, err := idempotencyKey(cmd)
		if err != nil {
			return err
		}
		input.planKey = key
		params["Idempotency-Key"] = key
	}
	if slices.Contains(op.headers, "If-Match") {
		match, err := reviewedPlanMatch(cmd)
		if err != nil {
			return err
		}
		input.planMatch = match
		params["If-Match"] = match
	}
	if slices.Contains(op.headers, "Codename-Step-Up") && (!automaticMFA(op.ID) || cmd.Flags().Changed("step-up-file") || cmd.Flags().Changed("step-up-stdin")) {
		if cmd.Flags().Changed("totp-stdin") {
			return issue(errcode.CLI001, "arguments", "")
		}
		proof, err := applyProof(cmd)
		if err != nil {
			return err
		}
		input.stepUp = proof
		params["Codename-Step-Up"] = proof
	}
	return nil
}

func readOperationBody(cmd *cobra.Command, op operation, input *request) error {
	if op.ID == "planNotificationTest" && cmd.Flags().Changed("base-generation") {
		body, err := notificationTestBody(cmd)
		input.body = body
		return err
	}
	if op.form != nil && op.form.active() {
		if cmd.Flags().Changed("request-file") || cmd.Flags().Changed("from-stdin") {
			return usageIssue(cmd)
		}
		return op.form.read(input)
	}
	if fleetOptions(cmd, op.ID) {
		return readFleetOptions(cmd, op, input)
	}
	if op.ID == "createToken" {
		body, err := tokenInput(cmd)
		input.body = body
		if err == nil && nodeConfigSelected(cmd) {
			input.nodeConfig, err = readNodeConfig(cmd, input.ids[0], body)
		}
		return err
	}
	if op.ID == "releaseAgentQuarantine" && cmd.Flags().Changed("incident-id") {
		return quarantineRequest(cmd, input)
	}
	if emptyHumanBody(op.ID) && !cmd.Flags().Changed("request-file") && !cmd.Flags().Changed("from-stdin") {
		input.body = []byte("{}")
		return nil
	}
	body, err := requestBody(cmd)
	if err != nil {
		return err
	}
	input.body = body
	trimmed := bytes.TrimSpace(body)
	if !json.Valid(trimmed) || trimmed[0] != '{' {
		return issue(errcode.CLI001, "body", "--from-stdin")
	}
	if networkFlag(op) != "" {
		return serverNetworkInput(cmd, op, input)
	}
	return nil
}

func quarantineRequest(cmd *cobra.Command, input *request) error {
	if cmd.Flags().Changed("request-file") || cmd.Flags().Changed("from-stdin") {
		return issue(errcode.CLI001, "arguments", "")
	}
	incident, _ := cmd.Flags().GetString("incident-id")
	id, err := requiredID(incident, "--incident-id")
	if err != nil {
		return err
	}
	input.body, err = json.Marshal(client.AgentQuarantineReleaseInput{IncidentId: id})
	return err
}

func serverNetworkInput(cmd *cobra.Command, op operation, input *request) error {
	flag := networkFlag(op)
	body, err := decode[client.ServerPlan](input.body)
	if err != nil {
		return err
	}
	if cmd.Flags().Changed(flag) {
		value, _ := cmd.Flags().GetString(flag)
		provider := client.PrivateNetworkProvider(value)
		if !provider.Valid() || body.Spec.Network.Provider != "" && body.Spec.Network.Provider != provider {
			return issue(errcode.CLI001, "invalid", "--"+flag)
		}
		body.Spec.Network.Provider = provider
		updated, err := json.Marshal(body)
		if err != nil {
			return err
		}
		clear(input.body)
		input.body = updated
	}
	input.tailnet = body.Spec.Network.Provider == client.PrivateNetworkProviderTailscale && slices.Contains(op.Then, "issueTailnetJoin")
	return nil
}

func applicationPathName(cmd *cobra.Command, args []string) (string, error) {
	appName, _ := cmd.Flags().GetString("app-name")
	explicit := cmd.Flags().Changed("app-name")
	if explicit && (len(args) != 0 || !resourceName.MatchString(appName)) {
		return "", invalidOption("app-name")
	}
	if !explicit && len(args) == 1 && validate.UUID(args[0]) != nil && resourceName.MatchString(args[0]) {
		appName = args[0]
	}
	if appName != "" && cmd.Flags().Changed("app-id") {
		return "", issue(errcode.CLI001, "app.name-conflict", "--app-id")
	}
	return appName, nil
}

func pathInputs(cmd *cobra.Command, args, paths []string, scopes map[string]string) (request, error) {
	input := request{ids: make([]client.UID, len(paths))}
	for i, name := range paths {
		value, _ := cmd.Flags().GetString(name)
		if name == "app-id" && cmd.Flags().Lookup("app-name") != nil {
			appName, err := applicationPathName(cmd, args)
			if err != nil {
				return request{}, err
			}
			if appName != "" {
				input.names = append(input.names, namedReference{"app", appName, &input.ids[i]})
				continue
			}
		}
		if i == len(paths)-1 && len(args) == 1 {
			if value != "" {
				return request{}, issue(errcode.CLI001, "arguments", "")
			}
			value = args[0]
		}
		value = first(value, scopes[name])
		id, err := requiredID(value, "--"+name)
		if err != nil {
			return request{}, err
		}
		input.ids[i] = id
		if _, ok := scopes[name]; ok {
			scopes[name] = value
		}
	}
	return input, nil
}

// scopeSources names the global flag and variable that also supply a scope ID.
var scopeSources = map[string][2]string{
	"--org-id":         {"--org", "CODENAME_ORG"},
	"--project-id":     {"--project", "CODENAME_PROJECT"},
	"--environment-id": {"--environment", "CODENAME_ENVIRONMENT"},
}

func requiredID(value, label string) (client.UID, error) {
	var id client.UID
	if value == "" {
		missing := issue(errcode.CLI001, "required", label)
		if source, ok := scopeSources[label]; ok {
			return id, missing.hint("required.scope", label, source[0], source[1])
		}
		return id, missing
	}
	if validate.UUID(value) != nil || id.UnmarshalText([]byte(value)) != nil {
		return id, issue(errcode.CLI001, "invalid", label)
	}
	return id, nil
}

func readStdin(cmd *cobra.Command, maximum int64) ([]byte, error) {
	fromStdin, _ := cmd.Flags().GetBool("from-stdin")
	if !fromStdin {
		return nil, issue(errcode.CLI001, "required", "--from-stdin")
	}
	if totpStdin, _ := cmd.Flags().GetBool("totp-stdin"); totpStdin {
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	value, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maximum+1))
	if err != nil || len(value) == 0 || int64(len(value)) > maximum {
		clear(value)
		return nil, issue(errcode.CLI001, "body", "--from-stdin")
	}
	return value, nil
}

func (s *session) accept(op operation, params map[string]any) (string, error) {
	logs := op.ID == "getAppLogs"
	stream := op.ID == "streamOperation"
	if s.output == "ndjson" && !logs && !stream {
		return "", issue(errcode.CLI001, "invalid", "--output")
	}
	if stream || logs && (params["follow"] == true || s.output == "ndjson") {
		return ndjsonType, nil
	}
	return jsonType, nil
}

func (s *session) invoke(ctx context.Context, cmd *cobra.Command, op operation, api client.ClientInterface, link Connection, input request, guard protector) error {
	if op.ID == "applyChangePlan" {
		return s.apply(ctx, cmd, api, link, input, guard)
	}
	if op.ID == "planSecretSet" {
		return s.setSecret(ctx, cmd, api, link, input, guard)
	}
	if op.ID == "getAppLogs" && link.Accept == ndjsonType {
		return s.streamLogs(ctx, api, input, guard)
	}
	if op.ID == "streamOperation" {
		return s.wait(ctx, cmd, api, link, input, guard)
	}
	if input.join != nil {
		return s.resumeTailnet(ctx, cmd, api, *input.join, guard)
	}
	if input.stepUp != "" {
		guard = append(guard, input.stepUp)
	}
	response, err := op.call(ctx, api, input)
	if err != nil {
		return executionError(err)
	}
	if op.ID == "createToken" {
		return s.tokenIssued(ctx, cmd, link, response, guard)
	}
	data, err := readJSON(response, guard)
	if err != nil {
		return err
	}
	if op.Flow == "plan-apply" {
		if input.retirement != nil {
			if err := input.retirement.checkPlan(data); err != nil {
				return err
			}
		}
		return s.completePlan(ctx, cmd, api, link, data, input, guard)
	}
	return s.showResult(cmd, op, link, input, data, guard)
}

func (s *session) showResult(cmd *cobra.Command, op operation, link Connection, input request, data []byte, guard protector) error {
	var err error
	if op.ID == "getChangePlan" {
		return s.showPlan(data, guard, link, &input.ids[0])
	}
	if (op.ID == "getApproval" || op.ID == "approveApproval") && s.output == "table" {
		return s.showApproval(data, guard, input)
	}
	if op.ID == "getOperation" && s.output == "table" {
		return s.showOperation(data, guard, link, input.ids[0])
	}
	if op.ID == "getSecret" && s.output == "table" {
		return s.showSecret(data, guard, input.ids)
	}
	if op.ID == "getRelease" && s.output == "table" {
		return s.showRelease(data, guard, input.ids)
	}
	if input.auditAction != "" {
		data, err = filterAuditPage(data, input.auditAction)
		if err != nil {
			return err
		}
	}
	if err := s.show(data, guard); err != nil {
		return err
	}
	return diffExit(cmd, op, data)
}

func decode[T any](data []byte) (T, error) {
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return value, issue(errcode.CLI001, "body", "--from-stdin")
	}
	return value, nil
}

func executionError(err error) error {
	code := errcode.Of(err)
	if code != errcode.PLATFORM001 {
		return err
	}
	return issue(code, "connection", "")
}

func diffExit(cmd *cobra.Command, op operation, data []byte) error {
	exit, _ := cmd.Flags().GetBool("exit-code")
	if op.ID == "diffSpec" && exit {
		var diff client.SpecDifference
		if json.Unmarshal(data, &diff) != nil || diff.BaseGenerations == nil || diff.Diff == nil {
			return issue(errcode.PLATFORM001, "response", "")
		}
		if len(diff.Diff) != 0 {
			return exitStatus(10)
		}
	}
	return nil
}

func guardFor(link Connection) protector {
	var guard protector
	_ = link.Credential.Reveal(func(value []byte) error {
		guard = protector{string(value)}
		return nil
	})
	return guard
}

func canceled(ctx context.Context, operationID string) error {
	if ctx.Err() != nil {
		return &failure{code: errcode.CLI002, text: "wait", operation: operationID}
	}
	return nil
}

func requestBody(cmd *cobra.Command) ([]byte, error) {
	path, _ := cmd.Flags().GetString("request-file")
	fromStdin, _ := cmd.Flags().GetBool("from-stdin")
	if path != "" {
		if fromStdin {
			return nil, issue(errcode.CLI001, "arguments", "")
		}
		return readRequestFile(path, "--request-file")
	}
	if cmd.Flags().Changed("step-up-stdin") || cmd.Flags().Changed("totp-stdin") {
		return nil, issue(errcode.CLI001, "required", "--request-file")
	}
	data, err := readStdin(cmd, maxRequestInput)
	if err != nil {
		return nil, err
	}
	return requestObject(data, "--from-stdin")
}

const maxRequestInput = 1 << 20

func readRequestFile(path, label string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, issue(errcode.CLI001, "body", label)
	}
	defer func() { _ = root.Close() }()
	file, err := root.Open(filepath.Base(path))
	if err != nil {
		return nil, issue(errcode.CLI001, "body", label)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxRequestInput+1))
	if err != nil || len(data) > maxRequestInput {
		clear(data)
		return nil, issue(errcode.CLI001, "body", label)
	}
	return requestObject(data, label)
}

func requestObject(data []byte, label string) ([]byte, error) {
	trimmed := bytes.TrimSpace(data)
	if !json.Valid(trimmed) || trimmed[0] != '{' {
		clear(data)
		return nil, issue(errcode.CLI001, "body", label)
	}
	return data, nil
}
