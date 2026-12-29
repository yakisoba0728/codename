package cli

import (
	"encoding/json"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

// Render locally using exactly the reviewed CLI transformation. No lookup,
// file contents or public environment values are sent to an API here.
func (s *session) addComposeRender(root *cobra.Command) {
	cmd := ensureCommand(root, "compose render")
	cmd.Use = "render NAME"
	cmd.Args = cobra.ExactArgs(1)
	cmd.Short = s.message("Create a JSON file for console review offline", "콘솔 검토용 JSON 파일을 오프라인으로 생성")
	cmd.Long = s.message(
		"Render each service into a generation-bound declaration. Import the JSON into the target environment to check current references and permissions. Only explicitly public variables are included as values.",
		"서비스별 앱 선언과 기준 세대를 새 JSON 파일에 저장합니다. 콘솔의 대상 환경에서 가져와 현재 참조와 권한을 확인하세요. 공개를 허용한 변수만 값으로 포함합니다.")
	form := &planForm{FlagSet: cmd.Flags()}
	s.composeOptions(form)
	form.Var(new(singleSelector), "group-id", s.message("Docker placement group ID", "Docker 배치 그룹 ID"))
	form.Var(new(singleSelector), "server-id", s.message("Workload server ID", "워크로드 서버 ID"))
	form.Var(new(singleSelector), "spec-file", s.message("New JSON file for the console", "콘솔에 가져올 새 JSON 파일"))
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := s.setOutput(""); err != nil {
			return err
		}
		if !resourceName.MatchString(args[0]) {
			return usageIssue(cmd)
		}
		return s.renderCompose(cmd, form, args[0])
	}
}

func (s *session) renderCompose(cmd *cobra.Command, form *planForm, name string) error {
	group, err := form.uid("group-id")
	if err != nil {
		return err
	}
	server, err := form.uid("server-id")
	if err != nil {
		return err
	}
	stack, err := s.reviewComposeFile(form, name)
	if err != nil {
		return err
	}
	plan, err := stack.plan(group, server)
	if err != nil {
		return err
	}
	body, err := json.Marshal(plan)
	if err != nil {
		return issue(errcode.PLATFORM001, "response", "")
	}
	// The web importer limits the complete file including its final LF.
	if len(body)+1 > 1<<20 {
		return invalidOption("file")
	}
	out, err := newSecretOutput(cmd, "spec-file")
	if err != nil {
		return err
	}
	defer out.close()
	if err := out.write(string(body)); err != nil {
		return err
	}
	return s.writeValue(map[string]any{"written": true, "applications": len(plan.Documents), "referencesChecked": false}, nil)
}
