package compose_test

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/codename-dev/codename/internal/domain/compose"
)

func TestReadEnvFileBoundary(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"app.env":        {Data: []byte("A=1\n")},
		"conf/app.env":   {Data: []byte("A=1\n")},
		"link.env":       {Data: []byte("app.env"), Mode: fs.ModeSymlink},
		"linked/app.env": {Data: []byte("A=1\n")},
		"via":            {Data: []byte("linked"), Mode: fs.ModeSymlink},
		"dir.env/x":      {Data: []byte("A=1\n")},
		"large.env":      {Data: []byte(strings.Repeat("#", compose.MaxEnvFileBytes+1))},
		"syntax.env":     {Data: []byte("A=$HOME\n")},
	}
	cases := []struct {
		name string
		err  error
	}{
		{"app.env", nil},
		{"./conf/app.env", nil},
		{"link.env", compose.ErrUnsafeFile},
		{"via/app.env", compose.ErrUnsafeFile},
		{"dir.env", compose.ErrUnsafeFile},
		{"large.env", compose.ErrFileSize},
		{"syntax.env", compose.ErrEnvSyntax},
		{"missing.env", fs.ErrNotExist},
		{"../app.env", compose.ErrFilePath},
		{"conf/../app.env", compose.ErrFilePath},
		{"/etc/environment", compose.ErrFilePath},
		{`conf\app.env`, compose.ErrFilePath},
		{"C:/app.env", compose.ErrFilePath},
		{"~/.env", compose.ErrFilePath},
		{".", compose.ErrFilePath},
		{"", compose.ErrFilePath},
	}
	for _, tc := range cases {
		if _, err := compose.ReadEnvFile(fsys, tc.name); !errors.Is(err, tc.err) {
			t.Errorf("ReadEnvFile(%q) = %v, want %v", tc.name, err, tc.err)
		}
	}
}

func TestReadEnvFileNeedsLinkAwareFS(t *testing.T) {
	t.Parallel()
	plain := struct{ fs.FS }{fstest.MapFS{"app.env": {Data: []byte("A=1\n")}}}
	if _, err := compose.ReadEnvFile(plain, "app.env"); !errors.Is(err, compose.ErrUnsafeFile) {
		t.Fatalf("err = %v", err)
	}
}

func TestReadEnvFileSyntax(t *testing.T) {
	t.Parallel()
	src := "# comment\n\nexport A=1\nB = two words # note\nC='single $quoted'\nD=\"double\"\r\nE=\nF=#not-a-comment\n"
	fsys := fstest.MapFS{"app.env": {Data: []byte(src)}}
	vars, err := compose.ReadEnvFile(fsys, "app.env")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, entry := range vars {
		got[entry.Name] = entry.Value
		if entry.Source != compose.SourceEnvFile || entry.File != "app.env" {
			t.Fatalf("entry = %+v", entry)
		}
	}
	want := map[string]string{"A": "1", "B": "two words", "C": "single $quoted", "D": "double", "E": "", "F": "#not-a-comment"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("vars = %v", got)
	}
	for _, bad := range []string{"NAME\n", "1A=x\n", "A=\"$X\"\n", "A=\"a\\nb\"\n", "A='open\n", "A='x' trailing\n", "A=it's\n"} {
		if _, err := compose.ReadEnvFile(fstest.MapFS{"bad.env": {Data: []byte(bad)}}, "bad.env"); !errors.Is(err, compose.ErrEnvSyntax) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestCheckFilesMergesWithComposePrecedence(t *testing.T) {
	t.Parallel()
	src := web + "    env_file: [base.env, ./override.env]\n    environment: {MODE: inline}\n"
	project, problems := compose.Parse([]byte(src), compose.Options{})
	if project == nil {
		t.Fatalf("project rejected: %+v", problems)
	}
	fsys := fstest.MapFS{
		"base.env":     {Data: []byte("MODE=base\nLEVEL=1\nONLY_BASE=yes\n")},
		"override.env": {Data: []byte("LEVEL=2\n")},
	}
	if problems := compose.CheckFiles(fsys, project); problems != nil {
		t.Fatalf("problems = %+v", problems)
	}
	want := []compose.EnvVar{
		{Name: "LEVEL", Value: "2", Source: compose.SourceEnvFile, File: "override.env", Shadowed: []compose.Source{compose.SourceEnvFile}},
		{Name: "MODE", Value: "inline", Source: compose.SourceInline, Shadowed: []compose.Source{compose.SourceEnvFile}},
		{Name: "ONLY_BASE", Value: "yes", Source: compose.SourceEnvFile, File: "base.env"},
	}
	if got := project.Services[0].Environment; !reflect.DeepEqual(got, want) {
		t.Fatalf("environment = %+v", got)
	}
}

func TestCheckFilesReportsPointers(t *testing.T) {
	t.Parallel()
	project, problems := compose.Parse([]byte(web+"    env_file: [missing.env, link.env, bad.env]\n"), compose.Options{})
	if project == nil {
		t.Fatalf("project rejected: %+v", problems)
	}
	fsys := fstest.MapFS{
		"target.env": {Data: []byte("A=1\n")},
		"link.env":   {Data: []byte("target.env"), Mode: fs.ModeSymlink},
		"bad.env":    {Data: []byte("A=${B}\n")},
	}
	problems = compose.CheckFiles(fsys, project)
	requireProblem(t, problems, "/services/web/env_file/0", compose.RuleFile, compose.SeverityError)
	requireProblem(t, problems, "/services/web/env_file/1", compose.RuleFile, compose.SeverityError)
	requireProblem(t, problems, "/services/web/env_file/2", compose.RuleVariable, compose.SeverityError)
}
