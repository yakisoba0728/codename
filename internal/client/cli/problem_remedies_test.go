package cli

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
)

func TestEveryRegisteredCodeHasRemedy(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "../../platform/errcode/registry.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok || len(spec.Values) != 1 {
			return true
		}
		literal, ok := spec.Values[0].(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING || spec.Type == nil {
			return true
		}
		value, _ := strconv.Unquote(literal.Value)
		code := errcode.Code(value)
		if _, registered := errcode.Lookup(code); !registered {
			return true
		}
		checked++
		remedy := problemRemedies[code]
		if strings.TrimSpace(remedy.en) == "" || strings.TrimSpace(remedy.ko) == "" {
			t.Errorf("%s has no complete remedy", code)
		}
		return true
	})
	if checked < len(problemRemedies) {
		t.Errorf("checked %d codes but the table holds %d entries", checked, len(problemRemedies))
	}
}

func TestUsageErrorsNameTheToken(t *testing.T) {
	for _, test := range []struct {
		args          []string
		cause, remedy string
	}{
		{[]string{"nosuch"}, `Unknown command "nosuch" for "codename"`, "Run codename --help"},
		{[]string{"app", "nosuch"}, `Unknown command "nosuch" for "codename app"`, "Run codename app --help"},
		{[]string{"app", "deploy", "--bogus"}, `Unknown flag --bogus for "codename app deploy"`, "Run codename app deploy --help"},
		{[]string{"app", "deploy"}, "Required input is missing (--org-id)", "CODENAME_ORG"},
	} {
		exit, _, stderr := run(t, Options{}, append([]string{"--lang", "en"}, test.args...)...)
		if exit != 2 || !strings.Contains(stderr, "Cause "+test.cause) || !strings.Contains(stderr, "Remedy ") || !strings.Contains(stderr, test.remedy) {
			t.Errorf("%v: exit %d\n%s", test.args, exit, stderr)
		}
		if strings.Contains(stderr, "recovery steps") {
			t.Errorf("%v kept the generic remedy:\n%s", test.args, stderr)
		}
	}
	exit, _, stderr := run(t, Options{}, "--lang", "ko", "app", "nosuch")
	if exit != 2 || !strings.Contains(stderr, `원인 "codename app"에 없는 명령입니다: "nosuch"`) || !strings.Contains(stderr, "해결 codename app --help를 실행하세요") {
		t.Errorf("korean card:\n%s", stderr)
	}
}

func TestInvalidOutputFormatPrintsCard(t *testing.T) {
	exit, _, stderr := run(t, Options{}, "-o", "xml", "app", "list")
	if exit != 2 || !strings.Contains(stderr, "Cause ") || !strings.Contains(stderr, "Remedy Use -o table") {
		t.Errorf("exit %d\n%s", exit, stderr)
	}
}

func TestRetryableCaseRendering(t *testing.T) {
	const wire = `{"code":"E-RUN-002","status":422,"retryable":true,"requestId":"00000000-0000-4000-8000-000000000001"}`
	for _, test := range []struct {
		language, output string
		want, not        string
	}{
		{"en", "table", "Apply the same plan again in a moment", "recovery steps"},
		{"ko", "table", "잠시 뒤 같은 계획을 다시 적용하세요", "복구 절차"},
		{"en", "json", `"retryable":true`, ""},
	} {
		var problem wireProblem
		if err := json.Unmarshal([]byte(wire), &problem); err != nil {
			t.Fatal(err)
		}
		var stderr, stdout strings.Builder
		s := &session{Options: Options{Stderr: &stderr, Stdout: &stdout, Getenv: noEnv}, language: test.language, output: test.output}
		if exit := s.report(problemFailure(problem, nil)); exit != 1 {
			t.Errorf("%s exit = %d, want 1", test.language, exit)
		}
		got := stderr.String() + stdout.String()
		if !strings.Contains(got, test.want) || test.not != "" && strings.Contains(got, test.not) {
			t.Errorf("%s/%s output:\n%s", test.language, test.output, got)
		}
	}
	// A plain E-RUN-002 keeps the code default.
	plain := problemFailure(wireProblem{Code: errcode.RUN002, Status: 422}, nil)
	if plain.retryable || plain.remedy != "" {
		t.Errorf("plain E-RUN-002 became retryable: %+v", plain)
	}
	var out strings.Builder
	s := &session{Options: Options{Stdout: &out, Stderr: &out, Getenv: noEnv}, language: "en", output: "json"}
	if exit := s.report(plain); exit != 1 || !strings.Contains(out.String(), `"retryable":false`) {
		t.Errorf("plain exit %d\n%s", exit, out.String())
	}
}

func noEnv(string) string { return "" }
