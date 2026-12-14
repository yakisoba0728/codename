package compose_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/codename-dev/codename/internal/domain/compose"
)

var update = flag.Bool("update", false, "rewrite golden files")

// goldenOptions mirror what a plan supplies: Codename-provided values and the
// stack's SecretRefs. The interpolation file (the repository ignores .env, so
// the fixtures name it vars.env) is read from the fixture root.
var goldenOptions = compose.Options{
	Provided: map[string]string{"DOMAIN": "shop.codename.test"},
	Secrets:  map[string]string{"DB_PASSWORD": "shop-db-password", "API_TOKEN": "shop-api-token"},
}

func TestGolden(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"stack", "rejected"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, err := os.OpenRoot(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = root.Close() })
			got := render(t, root.FS())
			if bytes.Contains(got, []byte("leaked")) {
				t.Fatal("a secret value reached the result")
			}
			golden := filepath.Join("testdata", name+".golden.json")
			if *update {
				if err := os.WriteFile(golden, got, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("%s differs from %s (run with -update to inspect):\n%s", name, golden, got)
			}
		})
	}
}

func render(t *testing.T, fsys fs.FS) []byte {
	t.Helper()
	opts := goldenOptions
	dotenv, err := compose.ReadEnvFile(fsys, "vars.env")
	if err != nil {
		t.Fatal(err)
	}
	opts.DotEnv = dotenv
	src, err := fs.ReadFile(fsys, "compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	project, problems := compose.Parse(src, opts)
	if project != nil {
		problems = append(problems, compose.CheckFiles(fsys, project)...)
	}
	out, err := json.MarshalIndent(struct {
		Project  *compose.Project `json:"project"`
		Problems compose.Problems `json:"problems"`
	}{project, problems}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(out, '\n')
}
