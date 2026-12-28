package errcode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestRegistry(t *testing.T) {
	format := regexp.MustCompile(`^E-[A-Z]+-[0-9]{3}$`)
	for code, entry := range registry {
		if !format.MatchString(string(code)) || entry.Title == "" || entry.CLIExit < 1 || entry.CLIExit > 9 ||
			(entry.HTTPStatus != 0 && (entry.HTTPStatus < 400 || entry.HTTPStatus > 599)) {
			t.Errorf("invalid registry entry %s = %+v", code, entry)
		}
	}
	if len(registry) != 56 {
		t.Errorf("registry contains %d entries", len(registry))
	}
}

func TestError_Wrapping(t *testing.T) {
	secret := errors.New("secret-fixture")
	for _, tc := range []struct {
		input     error
		want      Code
		retryable bool
	}{
		{fmt.Errorf("outer: %w", New(AUTH004, secret)), AUTH004, true},
		{New("invalid", secret), PLATFORM001, false},
		{RES001, RES001, false},
		{Code("unregistered"), PLATFORM001, false},
		{secret, PLATFORM001, false},
		{nil, PLATFORM001, false},
		{(*Error)(nil), PLATFORM001, false},
	} {
		if code := Of(tc.input); code != tc.want || Retryable(tc.input) != tc.retryable {
			t.Errorf("%v: got %s want %s", tc.input, code, tc.want)
		}
	}
	wrapped := New(AUTH004, secret)
	var typed *Error
	if !errors.Is(wrapped, secret) || !errors.Is(wrapped, AUTH004) || errors.Is(wrapped, RES001) ||
		!errors.As(wrapped, &typed) {
		t.Fatal("errors.Is/As did not preserve class and cause")
	}
	if strings.Contains(fmt.Sprintf("%v %+v %#v", wrapped, wrapped, wrapped), secret.Error()) {
		t.Fatal("error formatting exposed cause")
	}
}

func TestToProblem(t *testing.T) {
	const requestID = "00000000-0000-4000-8000-000000000001"
	for _, tc := range []struct {
		input  Code
		want   Code
		status int
	}{
		{RES001, RES001, 404},
		{PLATFORM002, PLATFORM002, 503},
		{MCP001, PLATFORM001, 500},
		{STREAM002, PLATFORM001, 500},
	} {
		problem, err := ToProblem(New(tc.input, errors.New("private-source")), requestID)
		if err != nil || problem.Code != tc.want || problem.Status != tc.status ||
			problem.Type != "https://docs.codename.example/problems/"+string(tc.want) ||
			problem.Instance != "urn:uuid:"+requestID || problem.RequestID != requestID {
			t.Fatalf("problem projection: %+v, %v", problem, err)
		}
		data, err := json.Marshal(problem)
		if err != nil || strings.Contains(string(data), "private-source") {
			t.Fatal("unsafe projection")
		}
	}
	if _, err := ToProblem(RES001, "private-source"); !errors.Is(err, REQ006) {
		t.Fatalf("bad request ID: %v", err)
	}
}

func TestInvalidProblemFields(t *testing.T) {
	const requestID = "00000000-0000-4000-8000-000000000001"
	paths := make([]string, 40)
	for i := range paths {
		paths[i] = fmt.Sprintf("/documents/%d/spec/source/image", i)
	}
	problem, err := ToProblem(fmt.Errorf("plan: %w", Invalid(paths...)), requestID)
	if err != nil || problem.Code != REQ006 || problem.Status != 422 || len(problem.Errors) != maxFieldIssues ||
		problem.Errors[0] != (FieldIssue{Path: paths[0], Code: REQ006}) || problem.Errors[maxFieldIssues-1].Path != paths[maxFieldIssues-1] {
		t.Fatalf("field projection: %+v, %v", problem, err)
	}
	data, err := json.Marshal(problem)
	if err != nil || !strings.Contains(string(data), `"errors":[{"path":"/documents/0/spec/source/image","code":"E-REQ-006"}`) {
		t.Fatalf("field issues are not projected: %s", data)
	}
	plain, err := ToProblem(New(REQ006, errors.New("private-source")), requestID)
	data, _ = json.Marshal(plain)
	if err != nil || plain.Errors != nil || strings.Contains(string(data), `"errors"`) {
		t.Fatalf("a problem without fields carries %s", data)
	}
}

func TestCaseProblem(t *testing.T) {
	const request = "00000000-0000-4000-8000-000000000001"
	pending := Case{Code: RUN002, ID: ObservationPending}
	if !errors.Is(pending, RUN002) || Of(pending) != RUN002 || !Retryable(pending) {
		t.Fatalf("case lost its code or retry hint: %v", pending)
	}
	problem, err := ToProblem(fmt.Errorf("wrapped: %w", pending), request)
	entry, _ := LookupCase(RUN002, ObservationPending)
	if err != nil || problem.Code != RUN002 || problem.Status != 422 || !problem.Retryable || problem.Detail != entry.Detail {
		t.Fatalf("case problem = %+v, %v", problem, err)
	}
	if strings.ContainsAny(entry.Detail, "%{}$") {
		t.Errorf("case detail carries a runtime placeholder: %q", entry.Detail)
	}
	for name, err := range map[string]error{"plain code": RUN002, "coded": New(RUN002, nil),
		"unregistered case": Case{Code: RUN002, ID: "no-such-case"}, "case of another code": Case{Code: PLAN003, ID: ObservationPending}} {
		other, perr := ToProblem(err, request)
		base, _ := Lookup(Of(err))
		if perr != nil || other.Retryable || Retryable(err) || other.Detail != base.Title {
			t.Errorf("%s: problem = %+v, %v", name, other, perr)
		}
	}
	body, _ := json.Marshal(problem)
	if !strings.Contains(string(body), `"retryable":true`) {
		t.Errorf("wire body = %s", body)
	}
}

func TestCasesAreClosed(t *testing.T) {
	for code, byID := range cases {
		entry, ok := Lookup(code)
		if !ok || entry.Retryable {
			t.Errorf("%s: a case only raises retryable from false to true", code)
		}
		for id, c := range byID {
			if id == "" || c.Detail == "" {
				t.Errorf("%s/%s is incomplete", code, id)
			}
			if guide, _ := os.ReadFile("../../../docs/problems.md"); !strings.Contains(string(guide), "`"+string(code)+"` / `"+string(id)+"`") {
				t.Errorf("%s/%s is missing in problems.md", code, id)
			}
		}
	}
}
