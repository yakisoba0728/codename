package cli

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/codename-dev/codename/internal/client/cli/templatecatalog"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/spf13/cobra"
)

type templateInstall struct {
	item                             templatecatalog.Template
	name, image                      string
	group, server, claim             client.UID
	password, databaseURL, appSecret client.UID
}

func (s *session) addTemplateRender(root *cobra.Command) {
	cmd := ensureCommand(root, "template render")
	cmd.Use = "render NAME"
	cmd.Example = templateExample("render")
	cmd.Aliases = []string{"preview"}
	cmd.Args = cobra.ExactArgs(1)
	cmd.Short = s.message("Preview a private declaration offline or write a new JSON file", "비공개 선언 오프라인 미리보기 또는 새 JSON 파일로 저장")
	cmd.Long = s.message(
		"Verify the bundled development template and render a create-only SpecPlan locally. The file is an ordinary declaration. Use template plan and template apply to check the node, live references and approvals.",
		"내장한 개발용 템플릿을 검증하고 새 앱 전용 SpecPlan을 로컬에서 만듭니다. 파일은 일반 선언입니다. 노드·현재 참조·승인은 template plan과 template apply에서 확인하세요.")
	f := &planForm{FlagSet: cmd.Flags()}
	s.templateFlags(f)
	f.Var(new(singleSelector), "spec-file", s.message("Write JSON exclusively to a new file for console review", "콘솔 검토용 JSON을 새 파일에만 저장"))
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := s.templateOutput(); err != nil {
			return err
		}
		install, err := f.templateInstall(args[0], s.reviewTime())
		if err != nil {
			return err
		}
		plan, err := install.plan()
		if err != nil {
			return err
		}
		if f.Changed("spec-file") {
			return s.exportTemplate(cmd, plan)
		}
		if s.output == "table" {
			_, _ = fmt.Fprintln(s.Stderr, s.message("Development preview. The target and live references are unchecked.", "개발용 미리보기입니다. 대상과 현재 참조는 아직 확인하지 않았습니다."))
			s.output = "json"
		}
		return s.writeValue(plan, nil)
	}
}

func (s *session) exportTemplate(cmd *cobra.Command, plan client.SpecPlan) error {
	data, err := json.Marshal(plan)
	if err != nil || len(data)+1 > maxRequestInput {
		return issue(errcode.PLATFORM001, "response", "")
	}
	out, err := newSecretOutput(cmd, "spec-file")
	if err != nil {
		return err
	}
	defer out.close()
	if err := out.write(string(data)); err != nil {
		return err
	}
	return s.writeValue(map[string]any{"written": true, "applications": 1, "referencesChecked": false, "targetChecked": false, "official": false}, nil)
}

func (f *planForm) templateInstall(name string, now time.Time) (templateInstall, error) {
	var install templateInstall
	accepted, _ := f.GetBool("accept-development")
	if !accepted {
		return install, issue(errcode.CLI001, "required", "--accept-development")
	}
	c, err := readTemplates(now)
	if err != nil {
		return install, err
	}
	profile, _ := f.GetString("template")
	version, _ := f.GetString("template-version")
	digest, _ := f.GetString("template-digest")
	item, err := c.Select(profile, version, digest)
	if err != nil {
		return install, issue(errcode.CLI001, "template.pin", "--template / --template-version / --template-digest")
	}
	if !resourceName.MatchString(name) || item.Name == templatecatalog.PostgreSQL && !managedpg.ValidName(name) {
		return install, invalidOption("name")
	}
	install = templateInstall{item: item, name: name, image: item.Image}
	if f.Changed("image") {
		install.image, _ = f.GetString("image")
		if !item.AcceptsImage(install.image) {
			return install, invalidOption("image")
		}
	}
	if err := install.references(f); err != nil {
		return templateInstall{}, err
	}
	return install, nil
}

// Only IDs are substituted. Flags outside the selected profile are errors,
// including unexpected secret inputs that would otherwise be silently lost.
func (i *templateInstall) references(f *planForm) error {
	options := map[string]*client.UID{
		"volume-claim-id": &i.claim, "password-secret-id": &i.password,
		"database-url-secret-id": &i.databaseURL, "app-secret-id": &i.appSecret,
	}
	var err error
	if i.group, err = f.uid("group-id"); err != nil {
		return err
	}
	if i.server, err = f.uid("server-id"); err != nil {
		return err
	}
	for _, p := range i.item.Parameters {
		slot := options[p.Name]
		if slot == nil {
			return issue(errcode.CLI001, "template.catalog", "")
		}
		if *slot, err = f.uid(p.Name); err != nil {
			return err
		}
		delete(options, p.Name)
	}
	for key := range options {
		if f.Changed(key) {
			return invalidOption(key)
		}
	}
	if nonzeroID(i.databaseURL) && i.databaseURL == i.appSecret {
		return issue(errcode.CLI001, "template.secret", "--app-secret-id")
	}
	return nil
}

func (i templateInstall) plan() (client.SpecPlan, error) {
	var plan client.SpecPlan
	var spec client.ApplicationSpec
	var err error
	switch i.item.Name {
	case templatecatalog.PostgreSQL:
		spec, err = i.database()
	case templatecatalog.UptimeKuma, templatecatalog.Umami:
		spec, err = i.web()
	default:
		return plan, issue(errcode.CLI001, "template.catalog", "")
	}
	if err != nil {
		return plan, err
	}
	if err := addApplicationDocument(&plan, i.name, 0, spec); err != nil {
		return client.SpecPlan{}, err
	}
	return plan, nil
}

func (i templateInstall) database() (client.ApplicationSpec, error) {
	spec := managedpg.Spec{Engine: managedpg.PostgreSQL, Version: i.item.EngineVersion, VolumeClaimRef: work.ID(i.claim), GroupRef: work.ID(i.group)}
	volume := managedpg.Volume{AccessMode: "ReadWriteOnce", ServerRef: work.ID(i.server)}
	raw, err := managedpg.RenderImage(i.name, spec, volume, work.ID(i.password), i.image)
	var app client.ApplicationSpec
	if err != nil || json.Unmarshal(raw, &app) != nil {
		return app, issue(errcode.CLI001, "template.review", "")
	}
	return app, nil
}

func (i templateInstall) web() (client.ApplicationSpec, error) {
	t := i.item
	svc := client.ApplicationService{
		Type: "web", Availability: "replicated", Image: &i.image,
		Ports:  &[]client.ServicePort{{Name: "http", Protocol: "http", Port: t.Port}},
		Probes: &client.ServiceProbes{Readiness: &client.Probe{HttpGet: &client.ProbeHTTP{Path: t.ReadinessPath}, Interval: 10, Timeout: 3}},
	}
	if t.Name == templatecatalog.UptimeKuma {
		svc.Availability = "stateful"
		svc.Volumes = &[]client.VolumeMount{{ClaimRef: i.claim, MountPath: t.VolumePath}}
	} else {
		env := make(map[string]client.EnvValue, 2)
		delivery := make(map[string]client.ApplicationServiceSecretDelivery, 2)
		for key, id := range map[string]client.UID{"DATABASE_URL": i.databaseURL, "APP_SECRET": i.appSecret} {
			var value client.EnvValue
			if value.FromEnvSecretRef(client.EnvSecretRef{SecretRef: id}) != nil {
				return client.ApplicationSpec{}, issue(errcode.CLI001, "template.secret", "")
			}
			env[key], delivery[key] = value, "compat"
		}
		svc.Env, svc.SecretDelivery = &env, &delivery
	}
	return client.ApplicationSpec{
		Source:     &client.AppSource{Image: &i.image},
		Placements: []client.Placement{{Name: "primary", Service: t.Name, GroupRef: i.group, Replicas: 1, Scheduling: &client.Scheduling{ServerRef: &i.server}}},
		Services:   map[string]client.ApplicationService{t.Name: svc},
	}, nil
}
