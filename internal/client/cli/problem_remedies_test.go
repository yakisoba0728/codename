package cli

import (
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
