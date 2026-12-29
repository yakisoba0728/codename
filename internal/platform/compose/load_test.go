package compose

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func TestLoadUsesOnlyConfinedExplicitInput(t *testing.T) {
	const source = `services:
  web:
    image: registry.example.test/site:${VERSION}
    env_file: service.env
    environment:
      APP_TOKEN: ${TOKEN}
`
	sourceFS := fstest.MapFS{
		"compose.yaml": {Data: []byte(source)},
		"versions.env": {Data: []byte("VERSION=v1\n")},
		"service.env":  {Data: []byte("MODE=prod\n")},
		"other.yaml":   {Mode: fs.ModeSymlink, Data: []byte("compose.yaml")},
		"large.yaml":   {Data: []byte(strings.Repeat("a", MaxSourceBytes+1))},
	}
	project, problems := Load(sourceFS, "compose.yaml", "versions.env", map[string]string{"TOKEN": "password-ref"})
	if problems.HasErrors() || len(project.Services) != 1 || project.Services[0].Image.Tag != "v1" ||
		len(project.Services[0].Environment) != 2 || project.Services[0].Environment[0].SecretRef != "password-ref" {
		t.Fatalf("confined source failed: %v", problems)
	}
	t.Setenv("VERSION", "host-value")
	for _, bad := range [][2]string{{"compose.yaml", ""}, {"other.yaml", "versions.env"}, {"compose.yaml", "../versions.env"}, {"large.yaml", "versions.env"}} {
		if p, issues := Load(sourceFS, bad[0], bad[1], nil); p != nil || !issues.HasErrors() {
			t.Error("accepted unsafe or missing source")
		}
	}
}
