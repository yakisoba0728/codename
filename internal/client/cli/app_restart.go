package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

func (s *session) showApp(data []byte, guard protector, ids []client.UID) error {
	if err := s.show(data, guard); err != nil || aiCredential(guard) || len(ids) != 4 {
		return err
	}
	var app client.Application
	if json.Unmarshal(data, &app) != nil || app.Kind != "Application" || app.Status == nil || app.Status.Services == nil {
		return nil
	}
	m := app.Metadata
	if !matchesAppScope(m, ids) {
		return nil
	}
	scope := fmt.Sprintf(" --org %s --project %s --environment %s", ids[0], ids[1], ids[2])
	for _, service := range *app.Status.Services {
		if !resourceName.MatchString(service.Name) || service.LastExitCode == nil ||
			*service.LastExitCode == 0 && (service.OomKilled == nil || !*service.OomKilled) {
			continue
		}
		if _, ok := app.Spec.Services[service.Name]; app.Spec.Services != nil && !ok {
			continue
		}
		if _, err := fmt.Fprintf(s.Stdout, "\ncodename app logs %s --service %s --limit 100%s\ncodename app restart %s --service %s --base-generation %d --dry-run%s\n",
			m.Uid, service.Name, scope, m.Uid, service.Name, m.Generation, scope); err != nil {
			return err
		}
	}
	return nil
}

func matchesAppScope(m client.EnvironmentMetadata, ids []client.UID) bool {
	return len(ids) == 4 && m.Uid == ids[3] && nonzeroID(m.Uid) && m.Generation > 0 &&
		(!nonzeroID(m.Org) || m.Org == ids[0]) && (!nonzeroID(m.Project) || m.Project == ids[1]) &&
		(!nonzeroID(m.Environment) || m.Environment == ids[2])
}

func (s *session) appServices(w io.Writer, object map[string]any) error {
	if object["kind"] != "Application" {
		return nil
	}
	status, _ := object["status"].(map[string]any)
	if err := s.appPlacementRows(w, object, status); err != nil {
		return err
	}
	services, _ := status["services"].([]any)
	if len(services) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w, s.message("SERVICE\tREADY\tLAST EXIT\tREASON\tRESTARTS\tOBSERVED AT",
		"서비스\t준비됨\t종료 코드\t종료 원인\t재시작 횟수\t관측 시각")); err != nil {
		return err
	}
	for _, item := range services {
		service, _ := item.(map[string]any)
		name := textField(service, "name")
		exit, reason := s.appExit(service)
		if _, err := fmt.Fprintln(w, cell(name)+"\t"+cell(service["readyReplicas"])+"\t"+exit+"\t"+reason+
			"\t"+first(cell(service["restarts"]), "-")+"\t"+cell(service["observedAt"])); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}

func (s *session) appExit(service map[string]any) (string, string) {
	code, ok := service["lastExitCode"].(json.Number)
	if !ok {
		return "-", "-"
	}
	switch {
	case service["oomKilled"] == true:
		return code.String(), s.message("Out of memory (OOM)", "메모리 부족 (OOM)")
	case code.String() == "0":
		return "0", s.message("Normal exit", "정상 종료")
	default:
		return code.String(), s.message("Non-zero exit", "비정상 종료")
	}
}
