package cli

import (
	"encoding/json/v2"
	"fmt"
	"io"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

func (s *session) secretPlanOptions(cmd *cobra.Command, f *planForm, id string) string {
	if id == "planSecretRevoke" {
		gen := f.Int("base-generation", 0, s.message("Secret generation from secret show", "secret show에 표시된 시크릿 세대"))
		f.read = func(input *request) error {
			if *gen < 1 {
				return invalidOption("base-generation")
			}
			return input.encodePlan(client.PlanSecretRevokeJSONRequestBody{BaseGeneration: *gen})
		}
		return "<secret-ref-id> --base-generation 3"
	}
	f.String("app-id", "", s.message("Application ID", "앱 ID"))
	f.String("app-name", "", s.message("Exact application name in the selected environment", "선택한 환경의 앱 이름"))
	f.String("service", "web", s.message("Application service name", "앱 서비스 이름"))
	f.String("key", "", s.message("Environment variable name exposed to the service", "서비스에 제공할 환경 변수 이름"))
	f.Int("version", 0, s.message("Secret version number to pin", "고정할 시크릿 버전 번호"))
	f.String("delivery", "file", s.message("Secret delivery mode (file or compat)", "시크릿 전달 방식 (file 또는 compat)"))
	f.Int64("base-generation", 0, s.message("Application generation, read automatically if omitted", "앱 세대 번호, 생략하면 현재 앱에서 조회"))
	f.read = func(input *request) error { return f.readBinding(cmd, input) }
	return "<secret-ref-id> --app-name hello --service web --key DATABASE_URL --version 1 --delivery file"
}

func (f *planForm) readBinding(cmd *cobra.Command, input *request) error {
	key, _ := f.GetString("key")
	if !secretKey.MatchString(key) {
		return invalidOption("key")
	}
	version, _ := f.GetInt("version")
	if version < 1 {
		return invalidOption("version")
	}
	mode, _ := f.GetString("delivery")
	if !client.SecretBindingPlanDelivery(mode).Valid() {
		return invalidOption("delivery")
	}
	service, err := f.name("service")
	if err != nil {
		return err
	}
	gen, _ := f.GetInt64("base-generation")
	if f.Changed("base-generation") && gen < 1 {
		return invalidOption("base-generation")
	}
	if cmd.Flags().Changed("idempotency-key") && gen == 0 {
		return issue(errcode.CLI001, "required", "--base-generation")
	}
	plan := client.SecretBindingPlan{
		Key: key, Version: version, Service: service, Delivery: client.SecretBindingPlanDelivery(mode),
	}
	if err := f.reference(input, "app", &plan.ApplicationRef); err != nil {
		return err
	}
	input.appPlan = &appPlanInput{
		generation: gen, application: &plan.ApplicationRef,
		build: func(g int64, _ *client.Application) (any, error) {
			plan.BaseGeneration = g
			return plan, nil
		},
	}
	return nil
}

func (s *session) secretRows(w io.Writer, items []any) error {
	if _, err := fmt.Fprintln(w, s.message("KEY\tID\tGENERATION\tVERSION\tSTATUS\tREVIEW\tPURPOSE\tVERSION ID",
		"키\tID\t세대\t버전\t상태\t검토\t용도\t버전 ID")); err != nil {
		return err
	}
	for _, item := range items {
		secret, _ := item.(map[string]any)
		meta, _ := secret["metadata"].(map[string]any)
		spec, _ := secret["spec"].(map[string]any)
		status, _ := secret["status"].(map[string]any)
		review := "-"
		if status["needsReview"] == true {
			review = s.message("REQUIRED", "필요")
		}
		version := first(cell(status["version"]), cell(spec["version"]), "-")
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", cell(spec["key"]), cell(meta["uid"]),
			cell(meta["generation"]), version, cell(status["phase"]), review,
			first(cell(status["purpose"]), "-"), first(cell(status["versionRef"]), "-")); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) showSecret(data []byte, guard protector, ids []client.UID) error {
	if err := s.show(data, guard); err != nil || aiCredential(guard) || len(ids) != 2 {
		return err
	}
	var ref client.SecretRef
	if json.Unmarshal(data, &ref) != nil || ref.Kind != client.SecretRefKindSecretRef ||
		ref.Metadata.Org == nil || *ref.Metadata.Org != ids[0] || ref.Metadata.Uid != ids[1] ||
		ref.Metadata.Generation < 1 || ref.Status == nil || ref.Status.NeedsReview == nil || !*ref.Status.NeedsReview {
		return nil
	}
	_, err := fmt.Fprintf(s.Stdout, "\n%s\ncodename secret revoke %s --org-id %s --base-generation %d --dry-run\n",
		s.message("Delivery is on hold. Check affected services before revoking all versions. After approval and apply, read the new generation and set a replacement.",
			"시크릿 전달이 보류됐습니다. 모든 버전을 회수하기 전에 사용 중인 서비스를 확인하세요. 승인·적용 후 새 세대를 조회해 대체 값을 설정하세요."),
		ids[1], ids[0], ref.Metadata.Generation)
	return err
}
