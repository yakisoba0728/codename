package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

func (s *session) firstRunJoinCommand(ctx context.Context) *cobra.Command {
	var in firstRunOptions
	cmd := &cobra.Command{
		Use: "join", Short: s.message("Register a Docker server and issue separate workload enrollment files", "Docker 서버 등록 및 워크로드 가입 파일 발급"),
		Long: s.message("For a new workload only. Use a private directory containing the verified work.pub. Keep join.json here and securely transfer node.json and token to the node. Configure relays and edge nodes with token create instead.",
			"새 워크로드용입니다. 별도로 검증한 work.pub을 비공개 디렉터리에 두세요. join.json은 보관하고 node.json과 token만 노드로 안전하게 전달합니다. 릴레이와 에지는 token create에서 설정하세요."),
		Example: "  codename first-run join --join-dir /private/join --installation-id " + exampleID + " --trust-generation 1 --private-address 10.0.0.12",
	}
	s.firstRunServerFlag(cmd, &in)
	flags := cmd.Flags()
	flags.StringVar(&in.joinDir, "join-dir", "", s.message("Private directory for work.pub, token, node.json and join.json", "work.pub, token, node.json과 join.json을 둘 비공개 디렉터리"))
	flags.StringVar(&in.address, "private-address", "", s.t("fleet.address"))
	flags.StringVar(&in.installation, "installation-id", "", s.t("node.installation"))
	flags.Uint64Var(&in.trustGeneration, "trust-generation", 0, s.t("node.trust"))
	flags.StringVar(&in.publicKey, "signing-public-key-file", "", s.t("node.key"))
	s.bindFirstRun(ctx, cmd, &in, (*firstRun).join)
	return cmd
}

func (s *session) firstRunApproveCommand(ctx context.Context) *cobra.Command {
	var in firstRunOptions
	cmd := &cobra.Command{
		Use: "approve", Short: s.message("Compare an independent node fingerprint with the saved enrollment and approve", "저장한 가입 정보와 노드에서 별도로 받은 지문 대조 후 승인"),
		Long: s.message("Use a trusted node terminal to read the full CSR fingerprint, or transfer its private status --json file independently. Never use the API's fingerprint as input.",
			"신뢰하는 노드 터미널에서 CSR 지문 전체를 읽거나 status --json 파일을 별도 경로로 전달하세요. API에서 조회한 지문을 입력하지 마세요."),
		Example: "  codename first-run approve --join-dir /private/join\n  codename first-run approve --join-dir /private/join --node-status-file /private/status.json",
	}
	s.firstRunServerFlag(cmd, &in)
	cmd.Flags().StringVar(&in.joinDir, "join-dir", "", s.message("Private directory containing the original join.json", "원래 join.json이 있는 비공개 디렉터리"))
	cmd.Flags().StringVar(&in.statusFile, "node-status-file", "", s.message("Private status --json file obtained directly from the trusted node", "신뢰하는 노드에서 직접 받은 비공개 status --json 파일"))
	s.bindFirstRun(ctx, cmd, &in, (*firstRun).approve)
	return cmd
}

func (in firstRunOptions) validateStep(cmd *cobra.Command) error {
	switch cmd.Name() {
	case "join", "approve":
		if err := checkJoinDirectory(in.joinDir); err != nil {
			return err
		}
		if cmd.Name() == "approve" {
			if cmd.Flags().Changed("node-status-file") && in.statusFile == "" {
				return invalidOption("node-status-file")
			}
			return nil
		}
		if cmd.Flags().Changed("signing-public-key-file") && in.publicKey == "" {
			return invalidOption("signing-public-key-file")
		}
		return in.checkJoin()
	case "hello":
		return in.checkHello(cmd)
	}
	return nil
}

func checkJoinDirectory(dir string) error {
	invalid := issue(errcode.CLI001, "first.directory", "--join-dir")
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || validate.Text(dir, 4096) != nil {
		return invalid
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		return invalid
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return invalid
	}
	defer func() { _ = root.Close() }()
	if !validate.AllowsDirectory(root, validate.UserConfigDir) {
		return invalid
	}
	return nil
}

func (in firstRunOptions) checkJoin() error {
	if _, err := requiredID(in.installation, "--installation-id"); err != nil {
		return err
	}
	if in.trustGeneration == 0 {
		return invalidOption("trust-generation")
	}
	address, err := netip.ParseAddr(in.address)
	if err != nil || !validate.PrivateBackendIP(address) || address.String() != in.address {
		return invalidOption("private-address")
	}
	if _, err := readSigningPublicKey(in.keyFile()); err != nil {
		return err
	}
	for _, name := range []string{"join.json", "token", "node.json"} {
		if _, err := os.Lstat(filepath.Join(in.joinDir, name)); !errors.Is(err, os.ErrNotExist) {
			return issue(errcode.CLI001, "first.occupied", "--join-dir")
		}
	}
	return nil
}

func (in firstRunOptions) keyFile() string {
	return first(in.publicKey, filepath.Join(in.joinDir, "work.pub"))
}

// Server and Docker target IDs are distinct. A Ready server is reusable for
// Hello, but its enrollment is never replaced by this first-join workflow.
func (w *firstRun) workload(ctx context.Context, name string) (client.Server, error) {
	var found client.Server
	var id client.UID
	err := scanNamedPages(w.guard, func(token *string) (reply, error) {
		return w.read(ctx, "listServer", []client.UID{w.org}, client.ListServerParams{PageSize: new(100), PageToken: token, AcceptLanguage: &w.language})
	}, func(server client.Server) error {
		var refs []namedReference
		if server.Metadata.Name == name {
			refs = []namedReference{{kind: "server", name: name, target: &id}}
			if server.Status == nil || !server.Status.Phase.Valid() {
				return issue(errcode.PLATFORM001, "response", "")
			}
			found = server
			w.summary.Server, w.summary.ServerPhase = server.Metadata.Uid.String(), string(server.Status.Phase)
		}
		return matchPlacementServer(w.org, server, refs)
	})
	return found, err
}

func (w *firstRun) newWorkload(ctx context.Context, in firstRunOptions) (client.Server, error) {
	server, err := w.workload(ctx, in.server)
	if err != nil {
		return server, err
	}
	if !nonzeroID(server.Metadata.Uid) {
		spec := client.ServerSpec{Roles: []client.AgentRole{client.AgentRoleWorkload},
			Network: client.PrivateNetwork{Provider: client.PrivateNetworkProviderByo, PrivateAddress: &in.address}}
		if err := w.plan(ctx, "planServerAdd", []client.UID{w.org}, client.ServerPlan{Name: in.server, Spec: spec}); err != nil {
			return server, err
		}
		server, err = w.workload(ctx, in.server)
		if err != nil {
			return server, err
		}
	}
	address := server.Spec.Network.PrivateAddress
	if !nonzeroID(server.Metadata.Uid) || server.Status == nil || len(server.Spec.Roles) != 1 ||
		server.Spec.Network.Provider != client.PrivateNetworkProviderByo || address == nil || *address != in.address ||
		server.Status.Phase != client.CommonPhasePending && server.Status.Phase != client.CommonPhaseUnknown {
		return server, issue(errcode.RES002, "first.server", "--server-name")
	}
	return server, w.checkEnrollment(ctx, server.Metadata.Uid)
}

func (w *firstRun) checkEnrollment(ctx context.Context, server client.UID) error {
	return scanNamedPages(w.guard, func(token *string) (reply, error) {
		return w.read(ctx, "listEnrollment", []client.UID{w.org}, client.ListEnrollmentParams{PageSize: new(100), PageToken: token, AcceptLanguage: &w.language})
	}, func(e client.EnrollmentStatus) error {
		if !nonzeroID(e.Uid) || !e.Phase.Valid() || !e.TargetRef.Kind.Valid() || !nonzeroID(e.TargetRef.Uid) {
			return issue(errcode.PLATFORM001, "response", "")
		}
		if e.TargetRef.Kind == client.TargetRefKindServer && e.TargetRef.Uid == server &&
			(e.IdentityQuarantine != nil || e.Phase == client.EnrollmentStatusPhasePending || e.Phase == client.EnrollmentStatusPhaseApproved) {
			return issue(errcode.AGENT001, "first.enrolled", "")
		}
		return nil
	})
}

type joinReceipt struct {
	Organization client.UID `json:"organization"`
	Server       client.UID `json:"server"`
	Target       client.UID `json:"target"`
	Enrollment   client.UID `json:"enrollment"`
	ExpiresAt    time.Time  `json:"expiresAt"`
}

func (w *firstRun) join(ctx context.Context, in firstRunOptions) error {
	server, err := w.newWorkload(ctx, in)
	if err != nil {
		return err
	}
	op, err := exposedOperation("createToken")
	if err != nil {
		return err
	}
	// Use the existing token form and its role, public key, target, output
	// protection and MFA checks. No plaintext token goes through the wizard.
	form := &cobra.Command{}
	w.addOperationFlags(form, op)
	form.Flags().String("receipt", filepath.Join(in.joinDir, "join.json"), "")
	for name, value := range map[string]string{
		"kind": "enrollment", "target-id": server.Metadata.Uid.String(), "ttl": "10m",
		"credential-file": filepath.Join(in.joinDir, "token"), "node-config-file": filepath.Join(in.joinDir, "node.json"),
		"installation-id": in.installation, "signing-public-key-file": in.keyFile(),
		"trust-generation": strconv.FormatUint(in.trustGeneration, 10),
	} {
		if err := form.Flags().Set(name, value); err != nil {
			return invalidOption(name)
		}
	}
	req, err := w.input(form, nil, op, map[string]string{"org-id": w.org.String()}, map[string]any{"Accept-Language": w.language})
	if err != nil {
		return err
	}
	defer clear(req.body)
	defer clear(req.params)
	return w.issueJoin(ctx, form, op, req)
}

func (w *firstRun) issueJoin(ctx context.Context, cmd *cobra.Command, op operation, req request) error {
	file, err := newSecretOutput(cmd, "receipt")
	if err != nil {
		return err
	}
	defer file.close()
	var output tokenOutput
	defer output.close()
	cfg := req.nodeConfig
	if err := output.prepare(ctx, cmd, w.api, cfg, w.language, w.guard); err != nil {
		return err
	}
	key, err := hex.DecodeString(cfg.SigningPublicKey)
	if err != nil || len(key) != 32 {
		return invalidOption("signing-public-key-file")
	}
	prompt := fmt.Sprintf(w.message("Verify the %s public key SHA-256 %x independently.\nIssue a 10-minute workload grant for server %s, target %s, installation %s, trust generation %d?",
		"%s 공개 키의 SHA-256 %x을(를) 별도로 대조하세요.\n서버 %s, 대상 %s, 설치 %s, 신뢰 세대 %d에 10분짜리 워크로드 가입 권한을 발급할까요?"),
		cfg.SigningKeyID, sha256.Sum256(key), cfg.server, cfg.TargetID, cfg.InstallationID, cfg.TrustGeneration)
	if err := w.confirm(ctx, prompt); err != nil {
		return err
	}
	if err := w.fillMutationProof(ctx, cmd, w.api, op, &req, w.guard); err != nil {
		return err
	}
	defer clear(req.params)
	var sanitized bytes.Buffer
	issueSession := *w.session
	issueSession.output, issueSession.Stdout = "json", &sanitized
	// A failed reply may hide a successful issuance. Preserve an occupied
	// receipt path in that case so replay cannot silently mint another token.
	file.written = true
	defer func() {
		if file.file != nil {
			_ = file.file.Close()
		}
	}()
	var result struct {
		Metadata client.TokenMetadata `json:"metadata"`
	}
	if err := issueSession.createToken(ctx, output, op, w.api, req, w.guard); err != nil {
		_, _ = fmt.Fprintln(w.Stderr, w.t("first.occupied"))
		return err
	}
	if json.Unmarshal(sanitized.Bytes(), &result) != nil || !nonzeroID(result.Metadata.Uid) {
		return issue(errcode.PLATFORM001, "first.occupied", "")
	}
	receipt := joinReceipt{w.org, cfg.server, cfg.TargetID, result.Metadata.Uid, result.Metadata.ExpiresAt}
	data, err := json.Marshal(receipt)
	if err != nil || file.write(string(data)) != nil {
		return issue(errcode.PLATFORM001, "first.occupied", "")
	}
	file.file = nil // seal has already closed the descriptor.
	w.summary.Enrollment, w.summary.Target = receipt.Enrollment.String(), receipt.Target.String()
	w.summary.EnrollmentExpiry = receipt.ExpiresAt.UTC().Format(time.RFC3339)
	w.next("approve", "Keep join.json here. Securely transfer node.json, the separate token and the trusted node CA. Run codename-agent install on the node. Compare its enrollment ID before codename first-run approve.",
		"join.json은 보관하세요. node.json, 별도 토큰과 신뢰한 노드 CA를 안전하게 전달하고 노드에서 codename-agent install을 실행하세요. 가입 ID를 대조한 뒤 codename first-run approve를 실행합니다.")
	return nil
}

type pendingNodeStatus struct {
	Role        string     `json:"role"`
	Phase       string     `json:"phase"`
	Target      client.UID `json:"targetId"`
	Enrollment  client.UID `json:"enrollmentId"`
	Fingerprint string     `json:"fingerprint"`
	Expires     time.Time  `json:"requestExpiresAt"`
}

func privateJoinJSON(path string, target any) error {
	cmd := &cobra.Command{}
	cmd.Flags().String("file", path, "")
	contents, err := privateInput(cmd, "file", 4096)
	if err != nil || json.Unmarshal([]byte(contents), target, json.RejectUnknownMembers(true)) != nil {
		return issue(errcode.CLI001, "first.receipt", "")
	}
	return nil
}

func (w *firstRun) independentCSR(in firstRunOptions, receipt joinReceipt) (string, error) {
	if in.statusFile != "" {
		var status pendingNodeStatus
		if err := privateJoinJSON(in.statusFile, &status); err != nil {
			return "", err
		}
		if status.Phase != "awaiting-result" || status.Role != "workload" || !status.Expires.After(w.reviewTime()) ||
			status.Enrollment != receipt.Enrollment || status.Target != receipt.Target {
			return "", issue(errcode.AGENT001, "enrollment.mismatch", "")
		}
		return status.Fingerprint, nil
	}
	if w.ReadConfirmation == nil {
		return "", issue(errcode.CLI001, "first.terminal", "")
	}
	prompt := fmt.Sprintf(w.message("On the trusted node, verify enrollment %s and target %s. Enter the full sha256: CSR fingerprint from that terminal",
		"신뢰하는 노드에서 가입 %s과 대상 %s을 대조한 뒤 해당 터미널의 sha256: CSR 지문 전체를 입력하세요"), receipt.Enrollment, receipt.Target)
	fingerprint, err := w.ReadConfirmation(prompt)
	if err != nil {
		return "", issue(errcode.CLI001, "first.declined", "")
	}
	return fingerprint, nil
}

func (w *firstRun) approve(ctx context.Context, in firstRunOptions) error {
	var receipt joinReceipt
	if err := privateJoinJSON(filepath.Join(in.joinDir, "join.json"), &receipt); err != nil {
		return err
	}
	if !nonzeroID(receipt.Enrollment) || receipt.Organization != w.org || !receipt.ExpiresAt.After(w.reviewTime()) {
		return issue(errcode.AGENT001, "first.receipt", "")
	}
	server, err := w.workload(ctx, in.server)
	if err != nil {
		return err
	}
	if !nonzeroID(receipt.Server) || server.Metadata.Uid != receipt.Server {
		return issue(errcode.AGENT001, "first.receipt", "")
	}
	cfg := nodeInstallConfig{OrganizationID: w.org, server: receipt.Server}
	if err := cfg.resolveTarget(ctx, w.api, w.language, w.guard); err != nil {
		return err
	}
	if receipt.Target != cfg.TargetID {
		return issue(errcode.AGENT001, "first.receipt", "")
	}
	fingerprint, err := w.independentCSR(in, receipt)
	if err != nil {
		return err
	}
	hex, ok := strings.CutPrefix(fingerprint, "sha256:")
	digest, valid := nodeDigest(hex)
	if !ok || !valid {
		return issue(errcode.AGENT001, "enrollment.mismatch", "")
	}
	return w.approveCSR(ctx, receipt, enrollmentReview{target: client.TargetRef{Kind: client.TargetRefKindServer, Uid: receipt.Server}, fingerprint: fingerprint, csr: digest})
}

func (w *firstRun) approveCSR(ctx context.Context, receipt joinReceipt, review enrollmentReview) error {
	prompt := fmt.Sprintf(w.message("Approve the independently verified node for server %s, enrollment %s and fingerprint %s?",
		"별도로 대조한 서버 %s, 가입 %s, 지문 %s을 승인할까요?"), receipt.Server, receipt.Enrollment, review.fingerprint)
	if err := w.confirm(ctx, prompt); err != nil {
		return err
	}
	cmd := &cobra.Command{}
	key, err := idempotencyKey(cmd)
	if err != nil {
		return err
	}
	input := request{ids: []client.UID{w.org, receipt.Enrollment}, enrollment: &review, planKey: key}
	approval := *w.session
	approval.Stdout = io.Discard
	if err := approval.approveEnrollment(ctx, cmd, w.api, input, w.guard); err != nil {
		return err
	}
	w.summary.Enrollment, w.summary.Target = receipt.Enrollment.String(), receipt.Target.String()
	w.next("start-agent", "Wait for enrollment on the node. Start the agent with its generated agent.env, then verify Ready with codename first-run status.",
		"노드에서 가입 완료를 기다린 후 생성된 agent.env로 에이전트를 시작하세요. codename first-run status에서 Ready를 확인하세요.")
	return nil
}
