package rest

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

func TestFirstDeploymentDocument(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/examples/application.json")
	if err != nil {
		t.Fatal(err)
	}
	var input server.SpecInput
	if err := json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	docs, _, issues := reviewSpecInput(documentsPointer("validateSpec"), input.Documents)
	if issues == nil {
		t.Fatal("validateSpec must encode errors as an empty array on success")
	}
	if len(issues) != 0 || len(docs) != 1 || docs[0].key() != "Application/hello" {
		t.Fatalf("first deployment example must match its creation key: %+v", issues)
	}
	api := newAdvisoryAPI(t)
	for _, action := range []string{"validateSpec", "diffSpec", "planSpecApply"} {
		api.calls = nil
		op, _ := api.operation(action)
		body := map[string]any{"documents": input.Documents}
		if action == "planSpecApply" {
			body["baseGenerations"] = map[string]int{"Application/hello": 0}
		}
		status, code := api.send(op.method, advisoryPath(op.path, nil), body)
		if status != http.StatusNotFound || code != errcode.RES001 || len(api.calls) != 1 {
			t.Fatalf("%s: example did not reach authorization: %d %s", action, status, code)
		}
	}
}

func TestSpecValidateGitURLRequest(t *testing.T) {
	api := newAdvisoryAPI(t)
	key, _ := api.operation("validateSpec")
	for _, tc := range []struct {
		name, url string
		valid     bool
	}{
		{"HTTPS", "https://git.example.test/team/web.git", true},
		{"space", "https://git.example.test/team/web.git --fixture", false},
		{"tab", "https://git.example.test/team/\tweb.git", false},
		{"newline", "https://git.example.test/team/\nweb.git", false},
		{"HTTP", "http://git.example.test/team/web.git", false},
		{"SSH", "ssh://git.example.test/team/web.git", false},
		{"file", "file:///team/web.git", false},
		{"argument", "--fixture", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api.t, api.calls = t, nil
			body := advisoryBody(t, "planSpecApply")
			delete(body, "baseGenerations")
			put(t, body, "documents.0.spec.source", map[string]any{
				"git": map[string]string{"url": tc.url, "ref": "main"},
			})
			path := advisoryPath(key.path, nil)
			if !tc.valid {
				api.reject(key.method, path, body, errcode.REQ006)
				return
			}
			status, code := api.send(key.method, path, body)
			if status != http.StatusNotFound || code != errcode.RES001 || len(api.calls) != 1 {
				t.Fatalf("valid HTTPS URL did not reach authorization: %d %s", status, code)
			}
		})
	}
}

func TestApplicationDeclarationGitURL(t *testing.T) {
	for _, tc := range []struct {
		name, url string
		valid     bool
	}{
		{"HTTPS", "https://git.example.test/team/web.git", true},
		{"escaped path", "https://git.example.test/team%20name/web.git", true},
		{"space", "https://git.example.test/team/web.git --fixture", false},
		{"tab", "https://git.example.test/team/\tweb.git", false},
		{"newline", "https://git.example.test/team/\nweb.git", false},
		{"control", "https://git.example.test/team/\x7fweb.git", false},
		{"HTTP", "http://git.example.test/team/web.git", false},
		{"SSH", "ssh://git.example.test/team/web.git", false},
		{"file", "file:///team/web.git", false},
		{"missing host", "https:///team/web.git", false},
		{"empty hostname", "https://:443/team/web.git", false},
		{"argument", "--fixture", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, err := json.Marshal(server.ApplicationSpec{Source: &server.AppSource{Git: &server.GitSource{Url: tc.url, Ref: "main"}}})
			if err != nil {
				t.Fatal(err)
			}
			want := "/spec/source/git/url"
			if tc.valid {
				want = ""
			}
			if field := invalidDeclaration(declaration{Kind: "Application", Spec: spec}); field != want {
				t.Fatalf("invalid field %q, want %q", field, want)
			}
		})
	}
}

func TestSpecInputIssuesMatchAcrossValidationDiffAndApply(t *testing.T) {
	for _, field := range []string{"labels", "annotations"} {
		body := advisoryBody(t, "planSpecApply")
		put(t, body, "documents.0.metadata."+field, map[string]string{"stage": "demo"})
		raw, err := json.Marshal(body["documents"])
		if err != nil {
			t.Fatal(err)
		}
		var input []server.Declaration
		if err := json.Unmarshal(raw, &input); err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{"validateSpec", "diffSpec", "planSpecApply", "planImportBundle"} {
			pointer := documentsPointer(action)
			_, _, issues := reviewSpecInput(pointer, input)
			if len(issues) == 0 || issues[0].Path != pointer+"0/metadata/"+field {
				t.Fatalf("%s lost unsupported metadata: %+v", action, issues)
			}
		}
	}
}
