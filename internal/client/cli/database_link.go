package cli

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/codename-dev/codename/internal/client/rest"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/spf13/cobra"
)

type databaseLink struct {
	name, database   string
	generation       int
	consumer, server client.UID
	remove           bool
}

func (s *session) databaseLinkOptions(remove bool) workloadOptions {
	return func(cmd *cobra.Command, f *planForm) {
		cmd.Long = s.message("NAME is the consumer application. Review the application change, then release it. One single-service client can use each private database bridge. The password is mounted at /run/secrets/POSTGRES_PASSWORD.",
			"NAME은 DB를 사용할 앱 이름입니다. 앱 변경을 검토하고 다시 배포하세요. DB 전용망 하나에는 단일 서비스 앱 하나만 연결됩니다. 비밀번호 파일은 /run/secrets/POSTGRES_PASSWORD입니다.")
		f.Var(new(singleSelector), "database-id", s.message("Database application ID from data-service status", "data-service status에서 확인한 DB 앱 ID"))
		f.Var(new(singleSelector), "app-id", s.message("Consumer ID, otherwise resolve NAME", "사용할 앱 ID, 생략하면 이름으로 조회"))
		gen := f.Int("base-generation", 0, s.message("Consumer application generation", "DB를 사용할 앱의 현재 세대 번호"))
		if !remove {
			f.String("database", "postgres", s.message("Logical database name", "논리 DB 이름"))
		}
		f.read = func(input *request) error { return s.readDatabaseLink(input, f, *gen, remove) }
	}
}

func (s *session) readDatabaseLink(input *request, f *planForm, gen int, remove bool) error {
	name, err := f.name("name")
	if err != nil {
		return err
	}
	id, err := f.uid("database-id")
	if err != nil {
		return err
	}
	if gen < 1 {
		return invalidOption("base-generation")
	}
	link := databaseLink{name: name, server: id, generation: gen, remove: remove}
	if !remove {
		link.database, _ = f.GetString("database")
		if !work.ValidBackupDatabase(link.database) {
			return invalidOption("database")
		}
	}
	if f.Changed("app-id") {
		link.consumer, err = f.uid("app-id")
		if err != nil {
			return err
		}
	} else {
		input.names = append(input.names, namedReference{"app", name, &link.consumer})
	}
	input.resolve = func(ctx context.Context, api client.ClientInterface, ids []client.UID, guard protector) (any, error) {
		return link.plan(ctx, workloadLookup{api, ids, s.language, guard})
	}
	return nil
}

func (l workloadLookup) linkApp(ctx context.Context, id client.UID) (*client.Application, error) {
	if len(l.ids) != 3 {
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	res, err := rest.TakeResponse(l.api.GetApp(ctx, l.ids[0], l.ids[1], l.ids[2], id, &client.GetAppParams{AcceptLanguage: &l.lang}))
	if err != nil {
		return nil, executionError(err)
	}
	app, err := reviewedResource[client.Application](replyFrom(res), l.guard)
	if err != nil {
		return nil, err
	}
	m := app.Metadata
	if app.Kind != "Application" || m.Uid != id || m.Generation < 1 || m.Org != l.ids[0] || m.Project != l.ids[1] || m.Environment != l.ids[2] {
		return nil, issue(errcode.PLATFORM001, "response", "")
	}
	return &app, nil
}

func (link databaseLink) plan(ctx context.Context, l workloadLookup) (client.SpecPlan, error) {
	var plan client.SpecPlan
	if link.consumer == link.server {
		return plan, invalidOption("app-id")
	}
	app, err := l.linkApp(ctx, link.consumer)
	if err != nil {
		return plan, err
	}
	if app.Metadata.Name != link.name || app.Metadata.Generation != int64(link.generation) {
		return plan, issue(errcode.PLAN003, "", "--base-generation")
	}
	if len(app.Spec.Services) != 1 || len(app.Spec.Placements) != 1 {
		return plan, invalidOption("app-id")
	}
	p := &app.Spec.Placements[0]
	svc, ok := app.Spec.Services[p.Service]
	if !ok || p.Replicas != 1 || svc.Availability != "replicated" || svc.Volumes != nil {
		return plan, invalidOption("app-id")
	}
	if link.remove {
		err = link.detach(&svc)
	} else {
		err = link.attach(ctx, l, p, &svc)
	}
	if err != nil {
		return plan, err
	}
	raw, err := json.Marshal(svc)
	if _, ok := work.DockerStackSpec(link.name, p.Service, raw); !ok || err != nil {
		return plan, invalidOption("app-id")
	}
	app.Spec.Services[p.Service] = svc
	err = addApplicationDocument(&plan, link.name, link.generation, app.Spec)
	return plan, err
}

func (link databaseLink) attach(ctx context.Context, l workloadLookup, p *client.Placement, svc *client.ApplicationService) error {
	db, err := l.linkApp(ctx, link.server)
	if err != nil {
		return err
	}
	instance, err := databaseProfile(db)
	if err != nil {
		return err
	}
	if err = pinDatabaseClient(p, instance); err != nil {
		return err
	}
	if err = l.runtimeSecret(ctx, client.UID(instance.Password), "database-id"); err != nil {
		return err
	}
	return link.addClientEnvironment(svc, client.UID(instance.Password))
}

func pinDatabaseClient(p *client.Placement, db managedpg.Instance) error {
	if work.ID(p.GroupRef) != db.GroupRef {
		return invalidOption("database-id")
	}
	if p.Scheduling == nil {
		p.Scheduling = &client.Scheduling{}
	}
	pin := p.Scheduling.ServerRef
	if pin != nil && work.ID(*pin) != db.Server || p.Scheduling.Require != nil {
		return invalidOption("app-id")
	}
	p.Scheduling.ServerRef = new(client.UID(db.Server))
	return nil
}

func (link databaseLink) fields() map[string]string {
	return map[string]string{work.DatabaseApplicationKey: link.server.String(), "PGHOST": work.DatabaseHost(link.server.String()),
		"PGPORT": "5432", "PGUSER": managedpg.Role, "PGDATABASE": link.database}
}

func (link databaseLink) addClientEnvironment(svc *client.ApplicationService, password client.UID) error {
	if svc.Env == nil {
		svc.Env = new(map[string]client.EnvValue{})
	}
	if svc.SecretDelivery == nil {
		svc.SecretDelivery = new(map[string]client.ApplicationServiceSecretDelivery{})
	}
	env := *svc.Env
	if _, exists := env[work.ComposeProjectKey]; exists {
		return invalidOption("app-id")
	}
	for key, plain := range link.fields() {
		var value client.EnvValue
		if _, exists := env[key]; exists || value.FromEnvValue0(plain) != nil {
			return invalidOption("app-id")
		}
		env[key] = value
	}
	var value client.EnvValue
	if _, exists := env[work.DatabasePasswordKey]; exists || value.FromEnvSecretRef(client.EnvSecretRef{SecretRef: password}) != nil {
		return invalidOption("app-id")
	}
	if _, exists := (*svc.SecretDelivery)[work.DatabasePasswordKey]; exists {
		return invalidOption("app-id")
	}
	env[work.DatabasePasswordKey] = value
	(*svc.SecretDelivery)[work.DatabasePasswordKey] = "file"
	return nil
}

// Unbind does not need the database to be running or even still present.
// Only remove the exact reviewed marker, generated variables and file binding.
func (link databaseLink) detach(svc *client.ApplicationService) error {
	raw, err := json.Marshal(svc)
	before, ok := work.DockerStackSpec(link.name, "", raw)
	if err != nil || !ok || before.Database != link.server.String() || svc.Env == nil || svc.SecretDelivery == nil {
		return invalidOption("database-id")
	}
	env := maps.Clone(*svc.Env)
	for key := range link.fields() {
		delete(env, key)
	}
	delete(env, work.DatabasePasswordKey)
	if len(env) == 0 {
		svc.Env = nil
	} else {
		svc.Env = &env
	}
	delete(*svc.SecretDelivery, work.DatabasePasswordKey)
	if len(*svc.SecretDelivery) == 0 {
		svc.SecretDelivery = nil
	}
	return nil
}
