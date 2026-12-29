package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/client/cli/templatecatalog"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

func (s *session) addTemplateCommands(ctx context.Context, root *cobra.Command, groups map[string][]operation) {
	group := ensureCommand(root, "template")
	group.Short = s.message("Inspect and plan pinned development templates", "고정된 개발용 템플릿 조회 및 계획")
	group.Long = s.message(
		"Inspect bundled development examples offline. These are not official releases. A template creates one private application through the normal specification plan. Submit its image and deploy separately.",
		"내장한 개발용 예제를 오프라인으로 검토합니다. 공식 릴리스는 아직 없습니다. 일반 명세 계획으로 비공개 앱 하나를 만들고 이미지 제출과 배포는 별도로 진행합니다.")
	list := ensureCommand(root, "template list")
	list.Short = s.message("List local development examples and their pins", "로컬 개발용 예제와 고정값 목록")
	list.Args = cobra.NoArgs
	list.Example = "  codename template list -o json"
	list.RunE = s.inspectTemplates
	show := ensureCommand(root, "template show")
	show.Use = "show TEMPLATE"
	show.Short = s.message("Show the exact image, inputs and target requirements", "정확한 이미지와 필수 입력·대상 요건 확인")
	show.Args = cobra.ExactArgs(1)
	show.Example = "  codename template show postgresql\n  codename template show uptime-kuma\n  codename template show umami"
	show.RunE = s.inspectTemplates
	s.addTemplateRender(root)
	if op, ok := workloadOperation(groups["spec apply"], "planSpecApply"); ok {
		s.addWorkloadForm(ctx, root, op, "template plan", s.message("Check the target and review a creation plan", "대상 확인 및 생성 계획 검토"), s.templateOptions(true))
		s.addWorkloadForm(ctx, root, op, "template apply", s.message("Recheck and apply a reviewed creation plan", "검토한 생성 계획 재확인 및 적용"), s.templateOptions(false))
	}
}

func readTemplates(now time.Time) (templatecatalog.Catalog, error) {
	c, err := templatecatalog.Read(now)
	if err != nil {
		return c, issue(errcode.CLI001, "template.catalog", "")
	}
	return c, nil
}

func templateExample(action string) string {
	example := "  codename template show uptime-kuma\n  codename template " + action +
		` status --template uptime-kuma --template-version "$VERSION" --template-digest "$TEMPLATE_DIGEST" --accept-development` +
		` --group-id "$GROUP" --server-id "$SERVER" --volume-claim-id "$CLAIM"`
	if action == "render" {
		return example + " -o json"
	}
	example += ` --target-file node.json --idempotency-key "$REQUEST_KEY"`
	if action == "apply" {
		example += ` --plan-digest "$PLAN_DIGEST"`
	}
	return example
}

func (s *session) templateOutput() error {
	if err := s.setOutput(""); err != nil {
		return err
	}
	if s.output == "ndjson" {
		return invalidOption("output")
	}
	return nil
}

func (s *session) inspectTemplates(_ *cobra.Command, args []string) error {
	if err := s.templateOutput(); err != nil {
		return err
	}
	c, err := readTemplates(s.reviewTime())
	if err != nil {
		return err
	}
	if len(args) == 1 {
		selected, err := c.Lookup(args[0])
		if err != nil {
			return issue(errcode.CLI001, "template.pin", "")
		}
		c.Templates = []templatecatalog.Template{selected}
	}
	if s.output != "table" {
		return s.writeValue(c, nil)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%s  ·  %s %d  ·  %s %s\n",
		s.message("Development examples only. No official support.", "개발용 예제 전용 · 공식 지원 없음"),
		s.message("Index", "인덱스"), c.IndexVersion, s.message("Expires", "만료"), c.ExpiresAt.UTC().Format(time.RFC3339))
	for _, item := range c.Templates {
		fmt.Fprintf(&out, "\n%s  %s  ·  %s\n", item.Name, item.Version, cell(item.Title))
		if item.Revoked {
			fmt.Fprintln(&out, s.message("Revoked. Installation blocked.", "철회됨 · 설치 차단"))
			continue
		}
		fmt.Fprintf(&out, "--template %s --template-version %s --template-digest %s\n", item.Name, item.Version, item.Digest)
		if len(args) == 1 {
			s.templateDetails(&out, item)
		}
	}
	if len(args) == 0 {
		fmt.Fprintln(&out, s.message("\nSee codename template show TEMPLATE for inputs.", "\n필수 입력은 codename template show TEMPLATE에서 확인하세요."))
	}
	_, err = fmt.Fprint(s.Stdout, out.String())
	return err
}

func (s *session) templateDetails(out *strings.Builder, t templatecatalog.Template) {
	r := t.Requires
	fmt.Fprintf(out, "%s  %s\nlinux/amd64  %s\n", s.message("Image", "이미지"), t.Image, t.PlatformDigest)
	fmt.Fprintf(out, "Docker · %s %s · %d CPU · %d MiB RAM\n%s\n",
		s.message("workload version", "워크로드 버전"), t.MinVersion, r.MinResources.CPUs, r.MinResources.MemoryBytes>>20, strings.Join(r.Capabilities, ", "))
	if t.VolumePath != "" {
		fmt.Fprintf(out, "ReadWriteOnce · %d MiB · %s\n", r.MinResources.VolumeBytes>>20, t.VolumePath)
	}
	fmt.Fprint(out, "--group-id UUID --server-id UUID")
	for _, p := range t.Parameters {
		fmt.Fprintf(out, " --%s UUID", p.Name)
	}
	fmt.Fprintln(out)
	switch t.Name {
	case templatecatalog.PostgreSQL:
		fmt.Fprintln(out, s.message("One writer on a new claim. The password is delivered as a file.", "새 볼륨에 단일 쓰기 프로세스를 배치하고 암호를 파일로 전달합니다."))
	case templatecatalog.UptimeKuma:
		fmt.Fprintln(out, s.message("Private HTTP 3001. Configure the administrator privately. No Docker socket access.", "내부 HTTP 3001. 비공개 상태에서 관리자를 설정하세요. Docker 소켓에 접근하지 않습니다."))
		fmt.Fprintln(out, s.message("Use a new claim for /app/data. Existing ownership is preserved.", "/app/data에 새 볼륨을 지정합니다. 기존 볼륨의 소유권은 변경하지 않습니다."))
	case templatecatalog.Umami:
		fmt.Fprintln(out, s.message("Private HTTP 3000. Supply separate DATABASE_URL and APP_SECRET references (compat). Change the initial administrator password before publishing.", "내부 HTTP 3000. DATABASE_URL과 APP_SECRET에 별도 시크릿 참조를 지정합니다(compat). 공개 전 초기 관리자 암호를 변경하세요."))
		fmt.Fprintln(out, s.message("Use a dedicated PostgreSQL account reachable from the private app network. The template does not connect networks. Check /api/heartbeat.", "앱 내부망에서 접속 가능한 PostgreSQL 전용 계정을 사용합니다. 템플릿은 네트워크를 연결하지 않습니다. 배포 후 /api/heartbeat를 확인합니다."))
	}
	fmt.Fprintln(out, s.message("Use --accept-development. Planning and applying also require --target-file from codename-agent template-target.",
		"--accept-development로 개발용 예제 사용을 확인하세요. 계획·적용에는 codename-agent template-target으로 만든 --target-file이 필요합니다."))
}

func (s *session) templateFlags(f *planForm) {
	f.Var(new(singleSelector), "template", s.message("Bundled template name", "내장 템플릿 이름"))
	f.Var(new(singleSelector), "template-version", s.message("Exact template version from template list", "template list에 나온 정확한 템플릿 판본"))
	f.Var(new(singleSelector), "template-digest", s.message("OCI manifest digest from template list", "template list에 나온 OCI manifest 다이제스트"))
	f.Bool("accept-development", false, s.message("Accept a development example without official support", "공식 지원이 없는 개발용 예제 사용 확인"))
	f.Var(new(singleSelector), "image", s.message("Untagged registry mirror preserving the exact image index digest", "태그 없이 원본 이미지 인덱스 다이제스트를 유지하는 미러"))
	f.Var(new(singleSelector), "group-id", s.message("Docker placement group ID", "Docker 배치 그룹 ID"))
	f.Var(new(singleSelector), "server-id", s.message("Workload server ID", "워크로드 서버 ID"))
	f.Var(new(singleSelector), "volume-claim-id", s.message("Unused local claim ID for PostgreSQL or Uptime Kuma", "PostgreSQL 또는 Uptime Kuma의 미사용 로컬 볼륨 ID"))
	f.Var(new(singleSelector), "password-secret-id", s.message("PostgreSQL runtime password SecretRef ID", "PostgreSQL 런타임 암호 시크릿 참조 ID"))
	f.Var(new(singleSelector), "database-url-secret-id", s.message("Umami application DB URL SecretRef ID (compat)", "Umami 앱 DB URL 시크릿 참조 ID (compat)"))
	f.Var(new(singleSelector), "app-secret-id", s.message("Umami APP_SECRET SecretRef ID (compat)", "Umami APP_SECRET 시크릿 참조 ID (compat)"))
}
