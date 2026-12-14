package compose_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/domain/compose"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

const web = "services:\n  web:\n    image: registry.example.com/team/web:1.4\n"

func TestParseRejects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, path string
		rule            compose.Rule
	}{
		{"build", web + "    build: .\n", "/services/web/build", compose.RuleBuild},
		{"privileged", web + "    privileged: true\n", "/services/web/privileged", compose.RulePrivilege},
		{"cap_add", web + "    cap_add: [NET_ADMIN]\n", "/services/web/cap_add", compose.RulePrivilege},
		{"devices", web + "    devices: [/dev/fuse]\n", "/services/web/devices", compose.RulePrivilege},
		{"security_opt", web + "    security_opt: [seccomp:unconfined]\n", "/services/web/security_opt", compose.RulePrivilege},
		{"sysctls", web + "    sysctls: {net.core.somaxconn: 1024}\n", "/services/web/sysctls", compose.RulePrivilege},
		{"userns host", web + "    userns_mode: host\n", "/services/web/userns_mode", compose.RulePrivilege},
		{"host network", web + "    network_mode: host\n", "/services/web/network_mode", compose.RuleHostNamespace},
		{"host pid", web + "    pid: host\n", "/services/web/pid", compose.RuleHostNamespace},
		{"host ipc", web + "    ipc: host\n", "/services/web/ipc", compose.RuleHostNamespace},
		{"published port", web + "    ports: [\"8080:80\"]\n", "/services/web/ports", compose.RuleHostPort},
		{"volumes_from", web + "    volumes_from: [db]\n", "/services/web/volumes_from", compose.RuleHostMount},
		{"relative bind", web + "    volumes: [\"./data:/data\"]\n", "/services/web/volumes/0", compose.RuleHostMount},
		{"docker socket", web + "    volumes: [\"/var/run/docker.sock:/var/run/docker.sock\"]\n", "/services/web/volumes/0", compose.RuleHostMount},
		{"home bind", web + "    volumes: [\"~/data:/data\"]\n", "/services/web/volumes/0", compose.RuleHostMount},
		{"long bind", web + "    volumes:\n      - {type: bind, source: /srv, target: /srv}\n", "/services/web/volumes/0/type", compose.RuleHostMount},
		{"anonymous volume", web + "    volumes: [/data]\n", "/services/web/volumes/0", compose.RuleReference},
		{"undeclared volume", web + "    volumes: [\"data:/data\"]\n", "/services/web/volumes/0", compose.RuleReference},
		{"external volume", web + "volumes:\n  data:\n    external: true\n", "/volumes/data/external", compose.RuleExternal},
		{"volume driver", web + "volumes:\n  data:\n    driver: local\n", "/volumes/data/driver", compose.RuleExternal},
		{"external network", web + "networks:\n  edge:\n    external: true\n", "/networks/edge/external", compose.RuleExternal},
		{"undeclared network", web + "    networks: [edge]\n", "/services/web/networks/0", compose.RuleReference},
		{"proc mount", web + "    volumes: [\"data:/proc/x\"]\nvolumes: {data: }\n", "/services/web/volumes/0", compose.RuleMountPath},
		{"overlapping mounts", web + "    volumes: [\"a:/data\", \"b:/data/sub\"]\nvolumes: {a: , b: }\n", "/services/web/volumes/1", compose.RuleMountPath},
		{"unknown service key", web + "    working_dir: /app\n", "/services/web/working_dir", compose.RuleUnknownKey},
		{"unknown top-level key", web + "secrets: {}\n", "/secrets", compose.RuleUnknownKey},
		{"include", "include: [other.yaml]\n" + web, "/include", compose.RuleUnknownKey},
		{"replicas", web + "    deploy: {replicas: 2}\n", "/services/web/deploy/replicas", compose.RuleUnknownKey},
		{"reserved label", web + "    labels: {codename.example/spec: x}\n", "/services/web/labels/codename.example~1spec", compose.RuleReservedLabel},
		{"compose label", web + "    labels: [com.docker.compose.project=x]\n", "/services/web/labels/0", compose.RuleReservedLabel},
		{"short image", "services:\n  web:\n    image: nginx:1.27\n", "/services/web/image", compose.RuleImage},
		{"untagged image", "services:\n  web:\n    image: registry.example.com/web\n", "/services/web/image", compose.RuleImage},
		{"missing image", "services:\n  web:\n    restart: always\n", "/services/web/image", compose.RuleImage},
		{"no services", "name: demo\n", "/services", compose.RuleInvalidValue},
		{"service name", "services:\n  Web_1:\n    image: registry.example.com/web:1\n", "/services/Web_1", compose.RuleInvalidValue},
		{"duplicate key", web + "    image: registry.example.com/team/web:2\n", "/services/web/image", compose.RuleDuplicateKey},
		{"anchor", "x-base: &base {restart: always}\n" + web, "/x-base", compose.RuleYAMLFeature},
		{"merge key", web + "    <<: {restart: always}\n", "/services/web/<<", compose.RuleYAMLFeature},
		{"custom tag", web + "    command: !reset []\n", "/services/web/command", compose.RuleYAMLFeature},
		{"second document", web + "---\n" + web, "", compose.RuleYAMLFeature},
		{"syntax", "services: [\n", "", compose.RuleSyntax},
		{"host env list", web + "    environment: [HOME]\n", "/services/web/environment/0", compose.RuleHostEnv},
		{"host env map", web + "    environment: {HOME: }\n", "/services/web/environment/HOME", compose.RuleHostEnv},
		{"duplicate env", web + "    environment: [A=1, A=2]\n", "/services/web/environment/1", compose.RuleDuplicateKey},
		{"string command", web + "    command: npm start\n", "/services/web/command", compose.RuleInvalidValue},
		{"unknown dependency", web + "    depends_on: [db]\n", "/services/web/depends_on/0", compose.RuleReference},
		{"self dependency", web + "    depends_on: [web]\n", "/services/web/depends_on/0", compose.RuleReference},
		{"dependency condition", web + "    depends_on: {db: {condition: service_ready}}\n  db:\n    image: registry.example.com/db:1\n",
			"/services/web/depends_on/db/condition", compose.RuleInvalidValue},
		{"dependency cycle", web + "    depends_on: [db]\n  db:\n    image: registry.example.com/db:1\n    depends_on: [web]\n",
			"/services/db/depends_on", compose.RuleReference},
		{"restart", web + "    restart: sometimes\n", "/services/web/restart", compose.RuleInvalidValue},
		{"health test", web + "    healthcheck: {test: [curl, x]}\n", "/services/web/healthcheck/test", compose.RuleInvalidValue},
		{"health interval", web + "    healthcheck: {interval: soon}\n", "/services/web/healthcheck/interval", compose.RuleInvalidValue},
		{"cpu limit", web + "    deploy: {resources: {limits: {cpus: \"0\"}}}\n", "/services/web/deploy/resources/limits/cpus", compose.RuleInvalidValue},
		{"memory limit", web + "    deploy: {resources: {limits: {memory: 1.5g}}}\n", "/services/web/deploy/resources/limits/memory", compose.RuleInvalidValue},
		{"expose range", web + "    expose: [\"8000-8010\"]\n", "/services/web/expose/0", compose.RuleInvalidValue},
		{"unset variable", web + "    environment: {MODE: $MODE}\n", "/services/web/environment/MODE", compose.RuleVariable},
		{"required variable", web + "    environment: {MODE: \"${MODE:?set MODE}\"}\n", "/services/web/environment/MODE", compose.RuleVariable},
		{"bad interpolation", web + "    environment: {MODE: \"cost $5\"}\n", "/services/web/environment/MODE", compose.RuleVariable},
		{"secret in image", "services:\n  web:\n    image: registry.example.com/web:${TOKEN}\n", "/services/web/image", compose.RuleSecretPlacement},
		{"secret in text", web + "    environment: {URL: \"postgres://app:${TOKEN}@db\"}\n", "/services/web/environment/URL", compose.RuleSecretPlacement},
		{"env_file escape", web + "    env_file: ../shared.env\n", "/services/web/env_file", compose.RuleFilePath},
		{"env_file absolute", web + "    env_file: [/etc/environment]\n", "/services/web/env_file/0", compose.RuleFilePath},
		{"env_file home", web + "    env_file: [~/.env]\n", "/services/web/env_file/0", compose.RuleFilePath},
		{"mount mode", web + "    volumes: [\"data:/data:z\"]\nvolumes: {data: }\n", "/services/web/volumes/0", compose.RuleInvalidValue},
		{"tmpfs mount", web + "    volumes: [{type: tmpfs, target: /tmp}]\n", "/services/web/volumes/0/type", compose.RuleInvalidValue},
		{"mount option", web + "    volumes: [{source: data, target: /data, volume: {nocopy: true}}]\nvolumes: {data: }\n",
			"/services/web/volumes/0/volume", compose.RuleUnknownKey},
		{"mount read_only", web + "    volumes: [{source: data, target: /data, read_only: yes}]\nvolumes: {data: }\n",
			"/services/web/volumes/0/read_only", compose.RuleInvalidValue},
		{"mount without source", web + "    volumes: [{type: volume, target: /data}]\n", "/services/web/volumes/0", compose.RuleReference},
		{"volume name", web + "volumes: {\"-data\": }\n", "/volumes/-data", compose.RuleInvalidValue},
		{"network option", web + "networks: {backend: {internal: true}}\n", "/networks/backend/internal", compose.RuleUnknownKey},
		{"network alias", web + "    networks: {backend: {aliases: [api]}}\nnetworks: {backend: }\n",
			"/services/web/networks/backend/aliases", compose.RuleUnknownKey},
		{"dependency restart", web + "    depends_on: {db: {restart: true}}\n  db:\n    image: registry.example.com/db:1\n",
			"/services/web/depends_on/db/restart", compose.RuleUnknownKey},
		{"health retries", web + "    healthcheck: {retries: 0}\n", "/services/web/healthcheck/retries", compose.RuleInvalidValue},
		{"health disable", web + "    healthcheck: {disable: maybe}\n", "/services/web/healthcheck/disable", compose.RuleInvalidValue},
		{"health option", web + "    healthcheck: {probe: http}\n", "/services/web/healthcheck/probe", compose.RuleUnknownKey},
		{"pids limit", web + "    deploy: {resources: {limits: {pids: 10}}}\n", "/services/web/deploy/resources/limits/pids", compose.RuleUnknownKey},
		{"reservations", web + "    deploy: {resources: {reservations: {cpus: \"1\"}}}\n", "/services/web/deploy/resources/reservations", compose.RuleUnknownKey},
		{"mapping command", web + "    command: {run: x}\n", "/services/web/command", compose.RuleInvalidValue},
		{"null label list item", web + "    labels: [~]\n", "/services/web/labels/0", compose.RuleInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			project, problems := compose.Parse([]byte(tc.src), compose.Options{Secrets: map[string]string{"TOKEN": "api-token"}})
			if project != nil {
				t.Fatalf("project accepted: %+v", project)
			}
			requireProblem(t, problems, tc.path, tc.rule, compose.SeverityError)
		})
	}
}

func TestParseStripsRoutingLabels(t *testing.T) {
	t.Parallel()
	src := web + "    labels:\n      traefik.http.routers.web.rule: Host(`app.example.com`)\n      caddy: app.example.com\n      team: payments\n"
	project, problems := compose.Parse([]byte(src), compose.Options{})
	if project == nil {
		t.Fatalf("project rejected: %+v", problems)
	}
	requireProblem(t, problems, "/services/web/labels/traefik.http.routers.web.rule", compose.RuleRoutingLabel, compose.SeverityWarning)
	requireProblem(t, problems, "/services/web/labels/caddy", compose.RuleRoutingLabel, compose.SeverityWarning)
	if labels := project.Services[0].Labels; len(labels) != 1 || labels["team"] != "payments" {
		t.Fatalf("labels = %v", labels)
	}
	if problems.Err() != nil {
		t.Fatalf("warnings must not block: %v", problems.Err())
	}
}

func TestParseKeepsSecretsAsReferences(t *testing.T) {
	t.Parallel()
	src := web + "    environment:\n      - DB_PASSWORD=${DB_PASSWORD}\n      - MODE=$MODE\n"
	opts := compose.Options{
		DotEnv:   []compose.EnvVar{{Name: "MODE", Value: "base"}, {Name: "DB_PASSWORD", Value: "from-dotenv"}},
		Provided: map[string]string{"MODE": "override"},
		Secrets:  map[string]string{"DB_PASSWORD": "db-password"},
	}
	project, problems := compose.Parse([]byte(src), opts)
	if project == nil {
		t.Fatalf("project rejected: %+v", problems)
	}
	env := project.Services[0].Environment
	if !reflect.DeepEqual(env[0], compose.EnvVar{Name: "DB_PASSWORD", SecretRef: "db-password", Source: compose.SourceSecret}) {
		t.Fatalf("secret entry = %+v", env[0])
	}
	if env[1].Value != "override" || env[1].Source != compose.SourceInline {
		t.Fatalf("plain entry = %+v", env[1])
	}
	secret, plain := project.Substitutions[0], project.Substitutions[1]
	if !secret.Redacted || secret.Rendered != "" || !slices.Equal(secret.Variables[0].Shadowed, []compose.Source{compose.SourceDotEnv}) {
		t.Fatalf("secret substitution = %+v", secret)
	}
	if plain.Rendered != "override" || plain.Variables[0].Source != compose.SourceProvided {
		t.Fatalf("plain substitution = %+v", plain)
	}
}

func TestParseNormalizesOptionalForms(t *testing.T) {
	t.Parallel()
	src := "services:\n  db:\n    image: registry.example.com/db@sha256:" + strings.Repeat("ab", 32) + "\n" +
		"    volumes: [{type: volume, source: data, target: /data, read_only: true}, \"logs:/logs:ro\"]\n" +
		"    healthcheck: {test: [NONE]}\n    command: ~\n    expose: [\"5432/tcp\"]\n" +
		"    depends_on: [cache]\n  cache:\n    image: registry.example.com/cache:7\n    healthcheck: {disable: true}\n" +
		"volumes: {data: , logs: }\n"
	project, problems := compose.Parse([]byte(src), compose.Options{})
	if project == nil {
		t.Fatalf("project rejected: %+v", problems)
	}
	cache, db := project.Services[0], project.Services[1]
	want := []compose.Mount{{Volume: "data", Target: "/data", ReadOnly: true}, {Volume: "logs", Target: "/logs", ReadOnly: true}}
	if !db.Image.Pinned() || cache.Image.Pinned() || !reflect.DeepEqual(db.Mounts, want) || db.Command != nil ||
		!db.Healthcheck.Disable || db.Healthcheck.Test != nil || !cache.Healthcheck.Disable ||
		!slices.Equal(db.Expose, []uint16{5432}) || db.DependsOn[0] != (compose.Dependency{Service: "cache", Condition: "service_started"}) {
		t.Fatalf("services = %+v", project.Services)
	}
}

func TestParseKeepsEmptyCommandDistinct(t *testing.T) {
	t.Parallel()
	project, problems := compose.Parse([]byte(web+"    command: []\n"), compose.Options{})
	if project == nil {
		t.Fatalf("project rejected: %+v", problems)
	}
	service := project.Services[0]
	if service.Command == nil || len(service.Command) != 0 || service.Entrypoint != nil {
		t.Fatalf("command = %#v, entrypoint = %#v", service.Command, service.Entrypoint)
	}
}

func TestProblemsErr(t *testing.T) {
	t.Parallel()
	_, problems := compose.Parse([]byte(web+"    privileged: true\n    ports: [\"80:80\"]\n"), compose.Options{})
	problem, err := errcode.ToProblem(problems.Err(), "00000000-0000-4000-8000-000000000000")
	if err != nil || problem.Code != errcode.REQ006 || len(problem.Errors) != 2 ||
		problem.Errors[0].Path != "/services/web/privileged" || problem.Errors[1].Path != "/services/web/ports" {
		t.Fatalf("problem = %+v, err = %v", problem, err)
	}
	_, problems = compose.Parse([]byte(strings.Repeat("#", compose.MaxSourceBytes+1)), compose.Options{})
	if problem, err := errcode.ToProblem(problems.Err(), "00000000-0000-4000-8000-000000000000"); err != nil || problem.Code != errcode.REQ003 {
		t.Fatalf("oversize problem = %+v, err = %v", problem, err)
	}
	if (compose.Problems{}).Err() != nil {
		t.Fatal("no problems must be nil")
	}
}

func requireProblem(t *testing.T, problems compose.Problems, path string, rule compose.Rule, severity compose.Severity) {
	t.Helper()
	for _, problem := range problems {
		if problem.Path == path && problem.Rule == rule && problem.Severity == severity {
			return
		}
	}
	t.Fatalf("missing %s %s at %q in %+v", severity, rule, path, problems)
}
