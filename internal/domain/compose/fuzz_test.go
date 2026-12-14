package compose_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/codename-dev/codename/internal/domain/compose"
)

func FuzzParse(f *testing.F) {
	for _, name := range []string{"stack", "rejected"} {
		src, err := os.ReadFile(filepath.Join("testdata", name, "compose.yaml"))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(src)
	}
	f.Add([]byte(web + "    environment: [A=${DB_PASSWORD}, B=$$C]\n"))
	f.Add([]byte("a: &x [*x]\n"))
	f.Add([]byte("services: {web: {image: registry.example.com/w:1, depends_on: [web]}}\n"))
	f.Fuzz(func(t *testing.T, src []byte) {
		project, problems := compose.Parse(src, goldenOptions)
		again, repeated := compose.Parse(src, goldenOptions)
		if !reflect.DeepEqual(project, again) || !reflect.DeepEqual(problems, repeated) {
			t.Fatal("Parse is not deterministic")
		}
		if (project == nil) != problems.HasErrors() || (problems.Err() == nil) == problems.HasErrors() {
			t.Fatalf("project %v does not match problems %+v", project != nil, problems)
		}
		for _, problem := range problems {
			if problem.Path != "" && !strings.HasPrefix(problem.Path, "/") {
				t.Fatalf("problem path %q is not a JSON pointer", problem.Path)
			}
		}
		requireNoSecretValues(t, project)
	})
}

func requireNoSecretValues(t *testing.T, project *compose.Project) {
	t.Helper()
	if project == nil {
		return
	}
	for _, sub := range project.Substitutions {
		if sub.Redacted && sub.Rendered != "" {
			t.Fatalf("redacted substitution has a value: %+v", sub)
		}
	}
	for _, service := range project.Services {
		for _, env := range service.Environment {
			if env.SecretRef != "" && env.Value != "" {
				t.Fatalf("secret entry has a value: %+v", env)
			}
		}
	}
}

func FuzzInterpolate(f *testing.F) {
	for _, seed := range []string{"plain", "$$", "${A:-x}", "${A?}", "$A$B", "${A:+${B}}", "$"} {
		f.Add(seed)
	}
	vars := compose.NewVariables([]compose.EnvVar{{Name: "A", Value: "1"}}, nil, map[string]string{"B": "ref"})
	f.Fuzz(func(t *testing.T, text string) {
		got, refs, err := compose.Interpolate(text, vars)
		if !strings.Contains(text, "$") && (err != nil || got != text || refs != nil) {
			t.Fatalf("text without $ changed: %q -> %q, %v", text, got, err)
		}
		if err != nil && (got != "" || refs != nil) {
			t.Fatalf("failed interpolation returned output: %q, %+v", got, refs)
		}
	})
}

func FuzzReadEnvFile(f *testing.F) {
	for _, seed := range []string{"A=1\n", "export B='x $y'\n", "C=\"q\" # c\r\n", "D\n", "E=\"open\n", "F='\n"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		vars, err := compose.ReadEnvFile(fstest.MapFS{"f.env": {Data: data}}, "f.env")
		if err != nil && !errors.Is(err, compose.ErrEnvSyntax) && !errors.Is(err, compose.ErrFileSize) {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, entry := range vars {
			if entry.Source != compose.SourceEnvFile || entry.File != "f.env" || entry.Name == "" {
				t.Fatalf("entry = %+v", entry)
			}
		}
	})
}
