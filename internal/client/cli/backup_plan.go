package cli

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

func (s *session) backupOptions(cmd *cobra.Command, f *planForm, id string) string {
	switch id {
	case "planBackupVerify":
		// Verification records observations on an immutable generation-one archive.
		gen := f.Int("base-generation", 1, s.message("Immutable backup generation", "변경할 수 없는 백업 세대 번호"))
		f.read = func(input *request) error {
			if *gen < 1 {
				return invalidOption("base-generation")
			}
			return input.encodePlan(client.BaseGeneration{BaseGeneration: *gen})
		}
		return "<backup-id>"
	case "planBackupCreate":
		f.Var(new(singleSelector), "policy-id", s.message("Control plane backup policy ID", "관리 서버 백업 정책 ID"))
		gen := f.Int64("base-generation", 0, s.message("Policy generation, read automatically if omitted", "정책 세대 번호, 생략하면 자동 조회"))
		f.read = func(input *request) error { return s.readBackupJob(cmd, f, input, *gen) }
		return "--policy-id <policy-id>"
	}
	f.Var(new(singleSelector), "name", s.message("Resource name", "리소스 이름"))
	f.Int("base-generation", 0, s.message("Current generation, zero for creation", "현재 세대 번호, 새로 만들 때는 0"))
	if id == "planBackupDestination" {
		f.Var(new(singleSelector), "endpoint", s.message("S3 HTTPS endpoint without credentials or query parameters", "자격 증명과 쿼리를 제외한 S3 HTTPS 주소"))
		f.Var(new(singleSelector), "bucket", s.message("S3 bucket", "S3 버킷"))
		f.Var(new(singleSelector), "prefix", s.message("Object prefix without a trailing slash", "끝에 슬래시가 없는 객체 접두어"))
		f.Var(new(singleSelector), "credential-id", s.message("Organization backup secret version ID", "조직 백업용 시크릿 버전 ID"))
		f.Var(new(singleSelector), "credential-secret-id", s.message("Ready organization SecretRef for backup storage, resolved to a version before review", "검토 전에 버전을 조회할 조직 단위 백업 저장소 SecretRef ID"))
		f.read = func(input *request) error { return s.readBackupDestination(cmd, f, input) }
		return "--name archives --endpoint https://storage.example.test --bucket backups --credential-id <secret-version-id>"
	}
	cmd.Long += "\n" + s.message("Schedule the control plane database only. Back up application volumes separately.",
		"관리 서버 DB의 백업만 예약합니다. 앱 볼륨은 별도로 백업하세요.")
	f.Var(new(singleSelector), "installation-id", s.message("Control plane installation ID", "관리 서버 설치 ID"))
	f.Var(new(singleSelector), "destination-id", s.message("Verified backup destination ID", "검증된 백업 저장소 ID"))
	f.String("schedule", "daily", s.message("Schedule (daily)", "예약 주기 (daily, 매일)"))
	f.Int("retention-days", 0, s.message("Retention in days (1–365)", "보관 일수 (1~365)"))
	f.read = f.readBackupPolicy
	return "--name daily --installation-id <installation-id> --destination-id <destination-id> --retention-days 30"
}

func (f *planForm) backupResource() (string, int, error) {
	name, err := f.name("name")
	gen, _ := f.GetInt("base-generation")
	if gen < 0 {
		return "", 0, invalidOption("base-generation")
	}
	return name, gen, err
}

var (
	backupBucket = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
	backupPrefix = regexp.MustCompile(`^[a-zA-Z0-9_-]+(/[a-zA-Z0-9_-]+)*$`)
)

func (s *session) readBackupDestination(cmd *cobra.Command, f *planForm, input *request) error {
	plan, err := f.backupDestination()
	if err != nil {
		return err
	}
	if !f.Changed("credential-secret-id") {
		plan.CredentialRef, err = f.uid("credential-id")
		if err != nil {
			return err
		}
		return input.encodePlan(plan)
	}
	if f.Changed("credential-id") {
		return invalidOption("credential-secret-id")
	}
	if cmd.Flags().Changed("idempotency-key") {
		return issue(errcode.CLI001, "required", "--credential-id")
	}
	secret, err := f.uid("credential-secret-id")
	if err != nil {
		return err
	}
	input.resolve = func(ctx context.Context, api client.ClientInterface, _ []client.UID, guard protector) (any, error) {
		saved, err := s.selected(ctx)
		if err != nil {
			return nil, err
		}
		org, err := requiredID(s.scopes(saved)["org-id"], "--org")
		if err != nil {
			return nil, err
		}
		version, err := s.backupVersion(ctx, api, org, secret, guard)
		if err != nil {
			return nil, err
		}
		plan.CredentialRef = version
		return plan, nil
	}
	return nil
}

// Resolve only a usable organization-level backup secret. An older server
// without versionRef or purpose must not silently substitute the SecretRef UID.
func (s *session) backupVersion(ctx context.Context, api client.ClientInterface, org, id client.UID, guard protector) (client.UID, error) {
	response, err := api.GetSecret(ctx, org, id, &client.GetSecretParams{AcceptLanguage: &s.language})
	if err != nil {
		return client.UID{}, executionError(err)
	}
	type secretView struct {
		Kind     string                `json:"kind"`
		Metadata client.ScopedMetadata `json:"metadata"`
		Status   struct {
			Phase              string     `json:"phase"`
			Purpose            string     `json:"purpose"`
			ObservedGeneration int        `json:"observedGeneration"`
			Version            int        `json:"version"`
			VersionRef         client.UID `json:"versionRef"`
			NeedsReview        bool       `json:"needsReview"`
			PlatformGenerated  bool       `json:"platformGenerated"`
		} `json:"status"`
	}
	item, err := reviewedResource[secretView](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
	if err != nil {
		return client.UID{}, err
	}
	m, status := item.Metadata, item.Status
	if item.Kind != "SecretRef" || m.Uid != id || m.Org == nil || *m.Org != org || m.Generation < 1 {
		return client.UID{}, issue(errcode.PLATFORM001, "response", "")
	}
	if m.Project != nil || m.Environment != nil || status.Phase != "Ready" || status.Purpose != "backup" || status.NeedsReview ||
		status.PlatformGenerated || status.Version < 1 || status.ObservedGeneration != int(m.Generation) || status.VersionRef == (client.UID{}) || status.VersionRef == id {
		return client.UID{}, invalidOption("credential-secret-id")
	}
	return status.VersionRef, nil
}

func (f *planForm) backupDestination() (client.S3DestinationPlan, error) {
	name, gen, err := f.backupResource()
	if err != nil {
		return client.S3DestinationPlan{}, err
	}
	endpoint, _ := f.GetString("endpoint")
	bucket, _ := f.GetString("bucket")
	if !validReceiverURL(endpoint) {
		return client.S3DestinationPlan{}, invalidOption("endpoint")
	}
	if !backupBucket.MatchString(bucket) {
		return client.S3DestinationPlan{}, invalidOption("bucket")
	}
	plan := client.S3DestinationPlan{Name: name, BaseGeneration: gen, Endpoint: endpoint, Bucket: bucket}
	if f.Changed("prefix") {
		prefix, _ := f.GetString("prefix")
		if len(prefix) > 128 || !backupPrefix.MatchString(prefix) {
			return client.S3DestinationPlan{}, invalidOption("prefix")
		}
		plan.Prefix = &prefix
	}
	return plan, nil
}

func (f *planForm) readBackupPolicy(input *request) error {
	name, gen, err := f.backupResource()
	if err != nil {
		return err
	}
	installation, err := f.uid("installation-id")
	if err != nil {
		return err
	}
	destination, err := f.uid("destination-id")
	if err != nil {
		return err
	}
	schedule, _ := f.GetString("schedule")
	retention, _ := f.GetInt("retention-days")
	if schedule != "daily" {
		return invalidOption("schedule")
	}
	if retention < 1 || retention > 365 {
		return invalidOption("retention-days")
	}
	return input.encodePlan(client.BackupPolicyPlan{Name: name, BaseGeneration: gen, Spec: client.BackupPolicySpec{
		TargetRef: installation, DestinationRef: destination, Schedule: "daily", RetentionDays: retention,
	}})
}

func (s *session) readBackupJob(cmd *cobra.Command, f *planForm, input *request, generation int64) error {
	policy, err := f.uid("policy-id")
	if err != nil {
		return err
	}
	plan := client.BackupCreatePlan{PolicyRef: policy, BaseGeneration: generation}
	if f.Changed("base-generation") {
		if generation < 1 {
			return invalidOption("base-generation")
		}
		return input.encodePlan(plan)
	}
	if cmd.Flags().Changed("idempotency-key") {
		return issue(errcode.CLI001, "required", "--base-generation")
	}
	input.resolve = func(ctx context.Context, api client.ClientInterface, _ []client.UID, guard protector) (any, error) {
		response, err := api.GetBackupPolicy(ctx, policy, &client.GetBackupPolicyParams{AcceptLanguage: &s.language})
		if err != nil {
			return nil, executionError(err)
		}
		current, err := reviewedResource[client.BackupPolicy](reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
		if err != nil {
			return nil, err
		}
		if current.Kind != "BackupPolicy" || current.Metadata.Uid != policy || current.Metadata.Generation < 1 {
			return nil, issue(errcode.PLATFORM001, "response", "")
		}
		plan.BaseGeneration = current.Metadata.Generation
		return plan, nil
	}
	return nil
}

// A completed HTTP request can still report a failed storage probe. Preserve the
// server's full conditions on stdout and give scripts a nonzero exit status.
func backupProbeExit(data []byte) error {
	var result client.Verification
	if json.Unmarshal(data, &result) != nil || result.CheckedAt.IsZero() {
		return exitStatus(1)
	}
	verified := false
	for _, condition := range result.Conditions {
		if condition.Type == "StorageAccess" {
			if condition.Status != "True" {
				return exitStatus(1)
			}
			verified = true
		}
	}
	if !verified {
		return exitStatus(1)
	}
	return nil
}
